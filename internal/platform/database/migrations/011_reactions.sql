CREATE TABLE reactions (
 user_id BIGINT UNSIGNED NOT NULL,
 article_id BIGINT NOT NULL,
 kind ENUM('like','favorite') NOT NULL,
 issued BIGINT UNSIGNED NOT NULL DEFAULT 0,
 version BIGINT UNSIGNED NOT NULL DEFAULT 0,
 active BOOLEAN NOT NULL DEFAULT FALSE,
 updated_at DATETIME(6) NULL,
 PRIMARY KEY(user_id,article_id,kind),
 INDEX(article_id,kind,active),
 INDEX(user_id,kind,active,article_id),
 FOREIGN KEY (user_id) REFERENCES users(id),
 FOREIGN KEY (article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
