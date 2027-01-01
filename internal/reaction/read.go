package reaction

import "context"

type Favorite struct {
	Article   string `json:"article_id"`
	Available bool   `json:"available"`
	Title     string `json:"title,omitempty"`
}

func (s Store) Favorites(ctx context.Context, uid, before string) ([]Favorite, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.state='published',IF(a.state='published',v.content->>'$.title','')
 FROM reactions r JOIN articles a ON a.id=r.article_id
 LEFT JOIN article_versions v ON v.article_id=a.id AND v.version=a.version
 WHERE r.user_id=? AND r.kind='favorite' AND r.active AND r.article_id<? ORDER BY r.article_id DESC LIMIT 20`, uid, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Favorite{}
	for rows.Next() {
		var f Favorite
		if err = rows.Scan(&f.Article, &f.Available, &f.Title); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

type Summary struct {
	Likes     int64 `json:"likes"`
	Favorites int64 `json:"favorites"`
	Liked     bool  `json:"liked"`
	Saved     bool  `json:"saved"`
}

func (s Store) Summary(ctx context.Context, uid, id string) (Summary, error) {
	var r Summary
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(IF(kind='like',1,NULL)),COUNT(IF(kind='favorite',1,NULL)),
 COUNT(IF(kind='like' AND user_id=?,1,NULL)),COUNT(IF(kind='favorite' AND user_id=?,1,NULL))
 FROM articles a LEFT JOIN reactions r ON a.id=r.article_id AND r.active
 WHERE a.id=? AND a.state='published' GROUP BY a.id`, uid, uid, id).Scan(&r.Likes, &r.Favorites, &r.Liked, &r.Saved)
	return r, err
}
