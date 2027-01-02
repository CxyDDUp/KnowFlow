CREATE TABLE answers (
 id BIGINT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 article_id BIGINT NOT NULL,
 version BIGINT NOT NULL,
 operation_id VARBINARY(80) NOT NULL,
 question TEXT NOT NULL,
 answer TEXT NOT NULL,
 citations JSON NOT NULL,
 input_tokens BIGINT NOT NULL,
 output_tokens BIGINT NOT NULL,
 created_at DATETIME(6) NOT NULL,
 UNIQUE (user_id,operation_id),
 INDEX(user_id,article_id,id),
 FOREIGN KEY (user_id) REFERENCES users(id),
 FOREIGN KEY (article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
