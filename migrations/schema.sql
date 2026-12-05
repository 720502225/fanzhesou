-- ZhiParry storage schema (MySQL 8.0, utf8mb4).
--
-- Applied by the Go backend at startup (see internal/store.ApplySchema) and not
-- by a docker-entrypoint bind mount: Docker Desktop on Windows cannot bind-mount
-- /mnt/d paths into the Linux VM.
--
-- Rules:
--   * exactly four tables: debate_session, debate_run, argument_unit, llm_trace_log
--   * every statement is idempotent (CREATE TABLE IF NOT EXISTS)
--   * no triggers, no stored procedures, no DELIMITER statements
--   * llm_trace_log intentionally stores only token/latency metadata: prompt text,
--     API keys and request bodies must never be persisted here.
--
-- The statement splitter in internal/store handles this file as-is; keep one
-- statement per semicolon-terminated block and do not use DELIMITER.

CREATE TABLE IF NOT EXISTS debate_session (
  id                CHAR(36)      NOT NULL,
  question_title    VARCHAR(512)  NOT NULL DEFAULT '',
  target_quote      TEXT          NOT NULL,
  source_url        VARCHAR(1024) NOT NULL DEFAULT '',
  context_json      MEDIUMTEXT    NOT NULL,
  style             VARCHAR(16)   NOT NULL DEFAULT 'auto',
  extra_requirement VARCHAR(1024) NOT NULL DEFAULT '',
  page_kind         VARCHAR(16)   NOT NULL DEFAULT 'unknown',
  created_at        DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_session_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;

CREATE TABLE IF NOT EXISTS debate_run (
  id            CHAR(36)     NOT NULL,
  session_id    CHAR(36)     NOT NULL,
  status        VARCHAR(24)  NOT NULL DEFAULT 'queued',
  stage         VARCHAR(32)  NOT NULL DEFAULT '',
  route         VARCHAR(32)  NOT NULL DEFAULT '',
  xray_json     MEDIUMTEXT   NOT NULL,
  result_json   MEDIUMTEXT   NOT NULL,
  error_code    VARCHAR(64)  NOT NULL DEFAULT '',
  error_message VARCHAR(1024) NOT NULL DEFAULT '',
  zhihu_calls   INT UNSIGNED NOT NULL DEFAULT 0,
  llm_calls     INT UNSIGNED NOT NULL DEFAULT 0,
  cache_hit     TINYINT(1)   NOT NULL DEFAULT 0,
  created_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  completed_at  DATETIME(3)  NULL DEFAULT NULL,
  PRIMARY KEY (id),
  KEY idx_run_session (session_id),
  KEY idx_run_status_created (status, created_at),
  CONSTRAINT fk_run_session FOREIGN KEY (session_id)
    REFERENCES debate_session (id) ON DELETE CASCADE ON UPDATE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;

CREATE TABLE IF NOT EXISTS argument_unit (
  id               CHAR(36)      NOT NULL,
  source_url       VARCHAR(1024) NOT NULL DEFAULT '',
  source_url_hash  CHAR(64)      NOT NULL,
  source_title     VARCHAR(512)  NOT NULL DEFAULT '',
  quote            TEXT          NOT NULL,
  approach         TEXT          NOT NULL,
  analogy          TEXT          NOT NULL,
  tags             TEXT          NOT NULL,
  quality_score    DECIMAL(4,3)  NOT NULL DEFAULT 0.500,
  fact_verified    TINYINT(1)    NOT NULL DEFAULT 0,
  evidence_type    VARCHAR(32)   NOT NULL DEFAULT '',
  authority_level  VARCHAR(32)   NOT NULL DEFAULT '',
  vote_up_count    INT UNSIGNED  NOT NULL DEFAULT 0,
  source_published DATETIME(3)   NULL DEFAULT NULL,
  created_at       DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at       DATETIME(3)   NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_unit_url_hash (source_url_hash),
  KEY idx_unit_quality_updated (quality_score, updated_at),
  KEY idx_unit_evidence_type (evidence_type),
  FULLTEXT KEY ft_argument (quote, approach, analogy, tags) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;

CREATE TABLE IF NOT EXISTS llm_trace_log (
  id                CHAR(36)     NOT NULL,
  run_id            CHAR(36)     NOT NULL,
  stage             VARCHAR(32)  NOT NULL DEFAULT '',
  model             VARCHAR(64)  NOT NULL DEFAULT '',
  prompt_tokens     INT UNSIGNED NOT NULL DEFAULT 0,
  completion_tokens INT UNSIGNED NOT NULL DEFAULT 0,
  cached_tokens     INT UNSIGNED NOT NULL DEFAULT 0,
  cache_hit         TINYINT(1)   NOT NULL DEFAULT 0,
  ttft_ms           BIGINT       NOT NULL DEFAULT 0,
  created_at        DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_trace_run (run_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC;
