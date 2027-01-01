CREATE TABLE notifications (
 id BIGINT AUTO_INCREMENT PRIMARY KEY,
 recipient BIGINT UNSIGNED NOT NULL,
 actor BIGINT UNSIGNED NOT NULL,
 event_id BIGINT NOT NULL,
 kind ENUM('follow','like','comment','reply','published') NOT NULL,
 article_id BIGINT NULL,
 comment_id BIGINT NULL,
 created_at DATETIME(6) NOT NULL,
 seen BOOLEAN NOT NULL DEFAULT FALSE,
 UNIQUE(recipient,event_id,kind),
 INDEX(recipient,id),
 INDEX(recipient,seen,id)
) ENGINE=InnoDB;
