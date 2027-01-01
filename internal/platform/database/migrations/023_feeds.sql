CREATE TABLE feed_entries (
 recipient BIGINT UNSIGNED NOT NULL,
 article_id BIGINT NOT NULL,
 author_id BIGINT UNSIGNED NOT NULL,
 published_at DATETIME(6) NOT NULL,
 PRIMARY KEY(recipient,article_id),
 INDEX(recipient,published_at,article_id),
 INDEX(article_id),
 INDEX(author_id,recipient)
) ENGINE=InnoDB;
