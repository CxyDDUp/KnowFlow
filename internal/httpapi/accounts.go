package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CxyDDUp/KnowFlow/internal/account"
	"github.com/gin-gonic/gin"
)

func (a *API) register(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Confirm  string `json:"confirm_password"`
	}
	if !readJSON(c, &in, maxRegisterBody) {
		return
	}
	p, err := a.Accounts.Register(c.Request.Context(), in.Username, in.Password, in.Confirm)
	if !failed(c, err) {
		c.JSON(201, registerResponse{p.ID, p.Username, p.Created})
	}
}

func (a *API) cookie(c *gin.Context, value string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: "kf_refresh", Value: value, Path: "/api/v1/auth", HttpOnly: true, Secure: a.SecureCookie, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func (a *API) tokens(c *gin.Context, p account.Pair, err error) {
	if failed(c, err) {
		return
	}
	a.cookie(c, p.Refresh, 7*86400)
	c.JSON(200, gin.H{"access_token": p.Access, "expires_in": 900})
}
func (a *API) login(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(c, &in, maxRegisterBody) {
		return
	}
	ctx := c.Request.Context()
	if !a.allow(c, "login", c.ClientIP()+"\x00"+strings.TrimSpace(in.Username), a.LoginQuota, false) {
		return
	}
	uid, err := a.Accounts.Authenticate(ctx, in.Username, in.Password)
	if failed(c, err) {
		return
	}
	p, err := a.Sessions.Login(ctx, uid, c.Request.UserAgent())
	a.tokens(c, p, err)
}

func (a *API) refresh(c *gin.Context) {
	// A custom header requires preflight for any cross-origin browser request.
	if c.GetHeader("X-KnowFlow-Refresh") != "1" || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
		reject(c, 403, "forbidden")
		return
	}
	raw, err := c.Cookie("kf_refresh")
	if err != nil {
		reject(c, 401, "unauthorized")
		return
	}
	p, err := a.Sessions.Rotate(c.Request.Context(), raw)
	a.tokens(c, p, err)
}

func (a *API) devices(c *gin.Context) {
	devices, err := a.Sessions.List(c.Request.Context(), actor(c))
	if !failed(c, err) {
		c.JSON(200, gin.H{"devices": devices})
	}
}
func (a *API) logout(c *gin.Context) {
	user := actor(c)
	sid := c.Param("device")
	if sid == "current" {
		sid = user.Device
	}
	if failed(c, a.Sessions.Logout(c.Request.Context(), user.Subject, sid)) {
		return
	}
	if sid == "" || sid == user.Device {
		a.cookie(c, "", -1)
	}
	c.Status(204)
}

func validID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0 && id[0] != '0'
}
func (a *API) profile(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		id = actor(c).Subject
	}
	if !validID(id) {
		reject(c, 400, "invalid_id")
		return
	}
	p, err := a.Accounts.Profile(c.Request.Context(), id)
	if !failed(c, err) {
		c.JSON(200, p)
	}
}
func (a *API) edit(c *gin.Context) {
	var in struct {
		Nickname *string `json:"nickname"`
		Avatar   *string `json:"avatar"`
		Bio      *string `json:"bio"`
	}
	if !readJSON(c, &in, 8192) {
		return
	}
	if in.Nickname == nil && in.Avatar == nil && in.Bio == nil {
		reject(c, 400, "invalid_profile")
		return
	}
	if in.Nickname != nil {
		*in.Nickname = strings.TrimSpace(*in.Nickname)
		if *in.Nickname == "" || utf8.RuneCountInString(*in.Nickname) > 64 {
			reject(c, 400, "invalid_nickname")
			return
		}
	}
	if in.Avatar != nil && *in.Avatar != "" {
		u, err := url.Parse(*in.Avatar)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(*in.Avatar) > 512 {
			reject(c, 400, "invalid_avatar")
			return
		}
	}
	if in.Bio != nil && utf8.RuneCountInString(*in.Bio) > 500 {
		reject(c, 400, "invalid_bio")
		return
	}
	if !failed(c, a.Accounts.Edit(c.Request.Context(), actor(c).Subject, in.Nickname, in.Avatar, in.Bio)) {
		a.profile(c)
	}
}
