CREATE TABLE knowledge (
 article_id BIGINT NOT NULL,
 version BIGINT NOT NULL,
 fingerprint BINARY(32) NOT NULL,
 model VARCHAR(128) NOT NULL,
 prompt_version VARCHAR(32) NOT NULL,
 state ENUM('pending','ready','unavailable') NOT NULL,
 reason VARCHAR(48) NOT NULL DEFAULT '',
 summary TEXT NULL,
 updated_at DATETIME(6) NOT NULL,
 PRIMARY KEY(article_id,version),
 INDEX(fingerprint,model,prompt_version),
 FOREIGN KEY(article_id) REFERENCES articles(id)
) ENGINE=InnoDB;
