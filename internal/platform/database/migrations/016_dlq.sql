CREATE TABLE dead_letters (
 topic VARCHAR(160) NOT NULL,
 shard INT NOT NULL,
 position_id BIGINT NOT NULL,
 consumer VARCHAR(64) NOT NULL,
 raw_message MEDIUMBLOB NOT NULL,
 created_at DATETIME(6) NOT NULL,
 resolved_at DATETIME(6),
 PRIMARY KEY(consumer,topic,shard,position_id)
) ENGINE=InnoDB;
