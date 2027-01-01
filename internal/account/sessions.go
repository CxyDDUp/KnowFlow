package account

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"sort"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

type Sessions struct {
	key   *rsa.PrivateKey
	cache *redis.Client
}

func Open(path, endpoint string) (*Sessions, error) {
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read KNOWFLOW_JWT_KEY")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, errors.New("expected RSA PEM key of at least 2048 bits")
	}
	options, err := redis.ParseURL(endpoint)
	if err != nil {
		return nil, errors.New("invalid KNOWFLOW_REDIS_URL")
	}
	options.DialTimeout = 500 * time.Millisecond
	options.ReadTimeout = 500 * time.Millisecond
	options.WriteTimeout = 500 * time.Millisecond
	options.MaxRetries = -1 // never repeat a rotation after an ambiguous network error
	options.ContextTimeoutEnabled = true
	return &Sessions{key, redis.NewClient(options)}, nil
}

func (s *Sessions) Close() error { return s.cache.Close() }

type Claims struct {
	jwt.RegisteredClaims
	Device string `json:"sid"`
}

type Pair struct{ Access, Refresh string }

func (s *Sessions) sign(uid, sid, audience, jti string, expiry time.Time) (string, error) {
	claims := Claims{jwt.RegisteredClaims{Issuer: "knowflow", Subject: uid, Audience: jwt.ClaimStrings{audience}, ID: jti, IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(expiry)}, sid}
	return jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(s.key)
}
func (s *Sessions) parse(raw, audience string) (Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return &s.key.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("knowflow"), jwt.WithAudience(audience), jwt.WithExpirationRequired())
	if err != nil || c.Subject == "" || c.ID == "" || c.Device == "" {
		return Claims{}, ErrAuth
	}
	return c, nil
}

func sessionKey(uid string) string { return "kf:sessions:" + uid }

// Only the current refresh JTI may advance this device. A stale signed refresh
// revokes its entire chain, including the access token just issued by a race.
var change = redis.NewScript(`
local key,sid,mode=KEYS[1],ARGV[1],ARGV[2]
local raw=redis.call("HGET",key,sid)
local d
if mode=="create" then
 if raw then return 0 end
 d={agent=ARGV[3]}
else
 if not raw then return 0 end
 d=cjson.decode(raw)
 if mode=="rotate" and d.jti~=ARGV[3] then
  redis.call("HDEL",key,sid)
  return 0
 end
end
if mode~="touch" then
 d.jti=ARGV[4]
 d.expires=tonumber(ARGV[5])
end
d.active=tonumber(ARGV[6])
if d.expires<=d.active then
 redis.call("HDEL",key,sid)
 return 0
end
redis.call("HSET",key,sid,cjson.encode(d))
redis.call("HEXPIREAT",key,d.expires,"FIELDS",1,sid)
return 1
`)

func (s *Sessions) update(ctx context.Context, uid, sid, mode, value, jti string, expiry int64) error {
	n, err := change.Run(ctx, s.cache, []string{sessionKey(uid)}, sid, mode, value, jti, expiry, time.Now().Unix()).Int()
	if err != nil {
		return ErrSessions
	}
	if n != 1 {
		return ErrAuth
	}
	return nil
}
func (s *Sessions) issue(ctx context.Context, uid, sid, mode, value string) (Pair, error) {
	now := time.Now()
	end := now.Add(7 * 24 * time.Hour)
	jti := rand.Text()
	access, err := s.sign(uid, sid, "access", rand.Text(), now.Add(15*time.Minute))
	if err != nil {
		return Pair{}, err
	}
	refresh, err := s.sign(uid, sid, "refresh", jti, end)
	if err != nil {
		return Pair{}, err
	}
	if err = s.update(ctx, uid, sid, mode, value, jti, end.Unix()); err != nil {
		return Pair{}, err
	}
	return Pair{access, refresh}, nil
}
func (s *Sessions) Login(ctx context.Context, uid, agent string) (Pair, error) {
	id, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return Pair{}, err
	}
	if len(agent) > 256 {
		agent = agent[:256]
	}
	return s.issue(ctx, uid, id.String(), "create", agent)
}
func (s *Sessions) Rotate(ctx context.Context, token string) (Pair, error) {
	c, err := s.parse(token, "refresh")
	if err != nil {
		return Pair{}, err
	}
	return s.issue(ctx, c.Subject, c.Device, "rotate", c.ID)
}
func (s *Sessions) Authorize(ctx context.Context, token string) (Claims, error) {
	c, err := s.parse(token, "access")
	if err != nil {
		return Claims{}, err
	}
	return c, s.update(ctx, c.Subject, c.Device, "touch", "", "", 0)
}

type Device struct {
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`
	Active  time.Time `json:"last_active"`
	Current bool      `json:"current"`
}

func (s *Sessions) List(ctx context.Context, c Claims) ([]Device, error) {
	records, err := s.cache.HGetAll(ctx, sessionKey(c.Subject)).Result()
	if err != nil {
		return nil, ErrSessions
	}
	list := make([]Device, 0, len(records))
	for id, raw := range records {
		var d struct {
			Agent  string
			Active int64
		}
		if json.Unmarshal([]byte(raw), &d) != nil {
			return nil, ErrSessions
		}
		list = append(list, Device{id, d.Agent, time.Unix(d.Active, 0).UTC(), id == c.Device})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Active.After(list[j].Active) })
	return list, nil
}
func (s *Sessions) Logout(ctx context.Context, uid, device string) error {
	var err error
	if device == "" {
		err = s.cache.Del(ctx, sessionKey(uid)).Err()
	} else {
		err = s.cache.HDel(ctx, sessionKey(uid), device).Err()
	}
	if err != nil {
		return ErrSessions
	}
	return nil
}
