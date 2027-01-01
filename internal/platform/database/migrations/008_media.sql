CREATE TABLE media (
 id BIGINT PRIMARY KEY,
 article_id BIGINT NOT NULL,
 owner_id BIGINT UNSIGNED NOT NULL,
 mime VARCHAR(32) NOT NULL,
 bytes BIGINT NOT NULL,
 digest CHAR(64) NOT NULL,
 state ENUM('pending','checking','ready','bound','invalid','deleting','deleted') NOT NULL,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 staged BOOLEAN NOT NULL DEFAULT TRUE,
 INDEX(article_id,state),
 INDEX(state,created_at),
 FOREIGN KEY(article_id) REFERENCES articles(id),
 FOREIGN KEY(owner_id) REFERENCES users(id)
) ENGINE=InnoDB;
