CREATE TABLE media_refs (
 media_id BIGINT NOT NULL,
 version BIGINT NOT NULL,
 PRIMARY KEY(media_id,version),
 FOREIGN KEY(media_id) REFERENCES media(id)
) ENGINE=InnoDB;
