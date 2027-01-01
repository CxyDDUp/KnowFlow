CREATE TABLE follows (
 follower BIGINT UNSIGNED NOT NULL,
 author BIGINT UNSIGNED NOT NULL,
 active BOOLEAN NOT NULL DEFAULT FALSE,
 version BIGINT NOT NULL DEFAULT 0,
 updated_at DATETIME(6) NOT NULL,
 PRIMARY KEY(follower,author),
 INDEX(author,active,follower),
 CHECK (follower!=author),
 FOREIGN KEY(follower) REFERENCES users(id),
 FOREIGN KEY(author) REFERENCES users(id)
) ENGINE=InnoDB;
