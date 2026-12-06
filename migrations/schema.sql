-- FanZheSou storage schema (MySQL 8.0, utf8mb4).
--
-- Applied idempotently by the Go backend at startup (internal/repo.ApplySchema) and
-- not by a docker-entrypoint bind mount: Docker Desktop on Windows cannot bind-mount
-- /mnt/d paths into the Linux VM.
--
-- Rules:
--   * product tables only: decisions, decision_feedback, decision_messages
--   * every statement is idempotent (CREATE TABLE IF NOT EXISTS / CREATE INDEX is
--     avoided on purpose; MySQL 8.0 has no CREATE INDEX IF NOT EXISTS)
--   * no triggers, no stored procedures, no DELIMITER statements
--   * no API key, token, prompt or Authorization header may ever be stored here
--   * decision_feedback uses the ngram FULLTEXT parser so Chinese topic search works
--     without a Chinese word segmenter; same-topic feedback is visible immediately.

CREATE TABLE IF NOT EXISTS decisions (
  id             CHAR(36)      NOT NULL,
  user_key       VARCHAR(128)  NOT NULL,
  decision_text  TEXT          NOT NULL,
  source_url     VARCHAR(1024) NOT NULL DEFAULT '',
  clarify_json   MEDIUMTEXT    NOT NULL,
  answers_json   MEDIUMTEXT    NOT NULL,
  status         VARCHAR(24)   NOT NULL DEFAULT 'clarifying',
  result_json    MEDIUMTEXT    NOT NULL,
  sim_json       MEDIUMTEXT    NOT NULL,
  outcome        VARCHAR(24)   NOT NULL DEFAULT '',
  saved_cost_cny DECIMAL(12,2) NOT NULL DEFAULT 0,
  free_charged   TINYINT(1)    NOT NULL DEFAULT 0,
  created_at     DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at     DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_decisions_user_created (user_key, created_at),
  KEY idx_decisions_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;

CREATE TABLE IF NOT EXISTS decision_feedback (
  id                    CHAR(36)      NOT NULL,
  decision_id           CHAR(36)      NULL DEFAULT NULL,
  user_key              VARCHAR(128)  NOT NULL DEFAULT '',
  topic                 VARCHAR(255)  NOT NULL DEFAULT '',
  decision_summary      VARCHAR(1024) NOT NULL DEFAULT '',
  verdict               VARCHAR(24)   NOT NULL DEFAULT 'worth_it',
  usage_duration        VARCHAR(64)   NOT NULL DEFAULT '',
  actual_exit_cost_cny  DECIMAL(12,2) NULL DEFAULT NULL,
  exit_cost_detail      VARCHAR(1024) NOT NULL DEFAULT '',
  hit_regret_points_json MEDIUMTEXT   NOT NULL,
  complaint_text        TEXT          NOT NULL,
  source                VARCHAR(16)   NOT NULL DEFAULT 'public',
  created_at            DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_feedback_decision (decision_id),
  KEY idx_feedback_created (created_at),
  KEY idx_feedback_verdict_created (verdict, created_at),
  KEY idx_feedback_topic (topic),
  FULLTEXT KEY ft_feedback_topic (topic, decision_summary, complaint_text) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;

CREATE TABLE IF NOT EXISTS decision_messages (
  id             CHAR(36)     NOT NULL,
  decision_id    CHAR(36)     NOT NULL DEFAULT '',
  branch         VARCHAR(64)  NOT NULL DEFAULT 'default',
  role           VARCHAR(16)  NOT NULL DEFAULT 'future_self',
  content        TEXT         NOT NULL,
  citations_json TEXT         NOT NULL,
  suggestions_json TEXT       NULL,
  round          TINYINT UNSIGNED NOT NULL DEFAULT 0,
  created_at     DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_messages_decision_round (decision_id, round, created_at),
  KEY idx_messages_decision_branch (decision_id, branch, round, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;
