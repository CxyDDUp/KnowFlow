CREATE TABLE articles (
  id BIGINT PRIMARY KEY,
  author_id BIGINT UNSIGNED NOT NULL,
  create_key VARBINARY(80) NOT NULL,
  create_digest BINARY(32) NOT NULL,
  draft JSON NOT NULL,
  revision BIGINT NOT NULL,
  version BIGINT NOT NULL DEFAULT 0,
  state ENUM('draft','published','withdrawn','deleted') NOT NULL,
  created_at DATETIME(6) NOT NULL,
  saved_at DATETIME(6) NOT NULL,
  published_at DATETIME(6),
  UNIQUE(author_id,create_key),
  INDEX(author_id,id),
  INDEX(state,published_at,id),
  FOREIGN KEY (author_id) REFERENCES users(id)
) ENGINE=InnoDB;
