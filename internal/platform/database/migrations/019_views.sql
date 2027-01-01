CREATE TABLE article_views (
 article_id BIGINT NOT NULL,
 visit_id VARBINARY(80) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(article_id,visit_id),
 INDEX(created_at,article_id),
 FOREIGN KEY(article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
