CREATE TABLE article_versions (
  article_id BIGINT NOT NULL,
  version BIGINT NOT NULL,
  content JSON NOT NULL,
  published_at DATETIME(6) NOT NULL,
  PRIMARY KEY(article_id,version),
  FOREIGN KEY(article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
