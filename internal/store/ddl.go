package store

// The DDL of LLD 2.3, with its blen(x) shorthand written out.

// FTSIfMissing makes entries_fts in a store file that was seeded without it (K11).
const FTSIfMissing = "CREATE VIRTUAL TABLE IF NOT EXISTS entries_fts USING fts5(text, why, labels, content='entries', tokenize='unicode61 remove_diacritics 2')"

// partA is in every store file.
const partA = `
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);   -- 'project_id', 'prefix', 'project_key'

CREATE TABLE entries (
  id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, num INTEGER NOT NULL UNIQUE,   -- project_id = meta project_id
  kind TEXT NOT NULL CHECK (kind IN ('rule','decision','task','dead_end','handoff')),
  text TEXT NOT NULL CHECK (length(CAST(text AS BLOB)) BETWEEN 1 AND 300),           -- cleaned (4.2)
  why TEXT NOT NULL DEFAULT '' CHECK (length(CAST(why AS BLOB)) <= 300),
  tokens TEXT NOT NULL,                  -- content tokens of text (A.1), sorted, space-joined
  neg INTEGER NOT NULL CHECK (neg IN (0,1)),   -- 1 = polarity(text) negative (A.3)
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  status TEXT NOT NULL CHECK (status IN ('proposed','active','archived','rejected')),
  hold INTEGER NOT NULL DEFAULT 0 CHECK (hold IN (0,1)),
  trust TEXT NOT NULL CHECK (trust IN ('owner','imported','claude','tool','code')),
  origin TEXT NOT NULL CHECK (origin IN ('pa_save','distiller','guard','migration','handoff','move')),
  labels TEXT NOT NULL DEFAULT '', imported_unverified INTEGER NOT NULL DEFAULT 0,
  moved_to TEXT,                         -- full id of the copy in another file (10.3)
  created_at TEXT NOT NULL, created_sid TEXT, created_chain TEXT,
  changed_at TEXT NOT NULL, changed_chain TEXT NOT NULL,   -- last create/edge/in-place text change: a chain id,
                                                           -- or 'pane', 'distiller', 'code', 'migration'
  status_source TEXT, rev INTEGER NOT NULL DEFAULT 1,      -- handoff revision or guard-line rebuild count
  content_hash TEXT NOT NULL);                             -- sha256(kind|text|why|priority|status|hold|rev)
CREATE INDEX entries_changed ON entries(changed_at);
CREATE VIRTUAL TABLE entries_fts USING fts5(text, why, labels, content='entries', tokenize='unicode61 remove_diacritics 2');
CREATE TABLE entry_vecs (entry_id TEXT PRIMARY KEY REFERENCES entries(id), model TEXT NOT NULL,
  vec BLOB NOT NULL);                    -- 1024 × float32, unit length, of text + "\n" + why (4.7)

CREATE TABLE sources (id INTEGER PRIMARY KEY, entry_id TEXT NOT NULL REFERENCES entries(id),
  quote TEXT NOT NULL CHECK (length(CAST(quote AS BLOB)) BETWEEN 2 AND 300), source_id TEXT NOT NULL,
  source_kind TEXT NOT NULL CHECK (source_kind IN ('typed','popup','pane','imported','claude','tool')),
  verified INTEGER NOT NULL, created_at TEXT NOT NULL);

CREATE TABLE links (from_id TEXT NOT NULL REFERENCES entries(id), to_id TEXT NOT NULL,   -- to_id: any file
  type TEXT NOT NULL CHECK (type IN ('replaces','depends_on')), created_at TEXT NOT NULL, source TEXT NOT NULL,
  PRIMARY KEY (from_id, to_id, type), CHECK (from_id <> to_id));

CREATE TABLE conflicts (id TEXT PRIMARY KEY, new_id TEXT NOT NULL REFERENCES entries(id),
  old_id TEXT NOT NULL,                  -- this file or another file of the candidate set (4.7)
  type TEXT NOT NULL CHECK (type IN ('replace','contradiction')), score REAL NOT NULL,
  reason TEXT NOT NULL CHECK (reason IN ('explicit','polarity','numbers')),
  status TEXT NOT NULL CHECK (status IN ('open','use_new','keep_old','keep_both','moot')),   -- moot: 4.10
  opened_at TEXT NOT NULL, closed_at TEXT, close_source TEXT,
  CHECK ((status = 'open') = (close_source IS NULL)));

CREATE TABLE questions (id TEXT PRIMARY KEY, tag TEXT NOT NULL UNIQUE,
  entry_id TEXT REFERENCES entries(id), conflict_id TEXT REFERENCES conflicts(id),
  chain TEXT,                            -- 4.10 chain table; NULL = any chain of the scope
  reasons TEXT NOT NULL,                 -- JSON array of 4.10 reasons
  op TEXT,                               -- operation questions only (15.3; common file)
  strict INTEGER NOT NULL CHECK (strict IN (0,1)),   -- 1 = has a strict option, or is an operation question (4.11)
  text TEXT NOT NULL CHECK (length(CAST(text AS BLOB)) <= 700 OR (strict = 1 AND length(CAST(text AS BLOB)) <= 1300)),
  options TEXT NOT NULL,                 -- JSON array of labels (2 to 4)
  status TEXT NOT NULL CHECK (status IN ('pending','answered','moot')),
  asked_at TEXT NOT NULL, answered_at TEXT, answer TEXT, answer_source TEXT);

CREATE TABLE applied (claim TEXT PRIMARY KEY, ts TEXT NOT NULL);   -- 2.1 cross-file write

CREATE TABLE handoff_notes (entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  title TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 80), done_so_far TEXT NOT NULL CHECK (length(CAST(done_so_far AS BLOB)) <= 600),
  next_step TEXT NOT NULL CHECK (length(CAST(next_step AS BLOB)) BETWEEN 1 AND 300), verify TEXT NOT NULL DEFAULT '' CHECK (length(CAST(verify AS BLOB)) <= 300),
  refs TEXT NOT NULL DEFAULT '' CHECK (length(CAST(refs AS BLOB)) <= 300),
  state TEXT NOT NULL CHECK (state IN ('open','done','withdrawn')), author_chain TEXT NOT NULL,
  closed_by_chain TEXT, closed_at TEXT);

CREATE TABLE autonomy_stats (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, entry_id TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('accept','changed','reject')), source TEXT NOT NULL, ts TEXT NOT NULL);
CREATE TABLE import_map (ledger_key TEXT NOT NULL, old_id TEXT NOT NULL, new_id TEXT NOT NULL, PRIMARY KEY (ledger_key, old_id));
CREATE TABLE import_lines (ledger TEXT NOT NULL, line_no INTEGER NOT NULL, raw TEXT NOT NULL, PRIMARY KEY (ledger, line_no));
CREATE TABLE import_proposals (entry_id TEXT PRIMARY KEY REFERENCES entries(id),   -- Fable pass (12.4)
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  level TEXT NOT NULL CHECK (level IN ('project','all')), run_id TEXT NOT NULL, created_at TEXT NOT NULL);
`

// partB is in the common file only.
const partB = `
CREATE TABLE projects (id INTEGER PRIMARY KEY, root TEXT NOT NULL UNIQUE, prefix TEXT NOT NULL UNIQUE
  CHECK ((prefix = 'ALL' AND id = 1) OR (prefix <> 'ALL' AND prefix GLOB '[A-Z][A-Z0-9]*' AND length(prefix) BETWEEN 2 AND 6)),
  name TEXT NOT NULL, project_key TEXT NOT NULL UNIQUE,
  md_file TEXT CHECK (md_file IN ('CLAUDE.md','CLAUDE.local.md')),   -- NULL = not chosen yet (10.4)
  created_at TEXT NOT NULL);
-- id 1 = the common file: root '', prefix 'ALL', name 'all projects', project_key 'common'

CREATE TABLE owner_inputs (            -- written only by hooks, the scan and pane actions; never by a model command
  source_id TEXT PRIMARY KEY, sid TEXT NOT NULL, chain TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('typed','popup','pane')),
  words TEXT NOT NULL,                 -- owner words, cleaned and masked; '' after the 30-day purge
  question TEXT NOT NULL DEFAULT '',   -- pop-up only: question text + option labels (model-written)
  labels TEXT NOT NULL DEFAULT '',     -- pop-up only: JSON array of chosen labels
  paste_suspect INTEGER NOT NULL DEFAULT 0, text_sha TEXT NOT NULL, ts TEXT NOT NULL,
  confirmed INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0,1)));   -- 4.3; pane rows 1
CREATE INDEX owner_inputs_chain ON owner_inputs(chain, ts);
CREATE TABLE consumed (source_id TEXT NOT NULL, command TEXT NOT NULL, target TEXT NOT NULL, ts TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('claimed','done')), claim TEXT NOT NULL UNIQUE,   -- 2.1
  PRIMARY KEY (source_id, command, target));

CREATE TABLE chains (chain TEXT PRIMARY KEY, cycle INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL,
  forked_from TEXT, merged_into TEXT, provisional INTEGER NOT NULL DEFAULT 0);
CREATE TABLE sessions (sid TEXT PRIMARY KEY, chain TEXT NOT NULL REFERENCES chains(chain), pred_sid TEXT,
  transcript TEXT NOT NULL, cwd TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT, last_hook_at TEXT,   -- started_at: 9.7 rule 1; never changes
  interactive INTEGER CHECK (interactive IN (0,1)),              -- NULL = not known yet (4.3)
  distill_off INTEGER NOT NULL DEFAULT 0, distill_fail_off INTEGER, distill_fails INTEGER NOT NULL DEFAULT 0,
  last_key_moment_distill TEXT);
CREATE TABLE scan_cursors (path TEXT PRIMARY KEY, sid TEXT NOT NULL, off INTEGER NOT NULL);  -- main and subagent files
CREATE TABLE compact_marks (uuid TEXT NOT NULL, sid TEXT NOT NULL, ts TEXT NOT NULL, PRIMARY KEY (uuid, sid));  -- 9.7 rule 2; kept 30 days
CREATE TABLE chat_projects (chain TEXT NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id),
  role TEXT NOT NULL CHECK (role IN ('primary','linked','declined')), source TEXT NOT NULL, created_at TEXT NOT NULL,
  PRIMARY KEY (chain, project_id));

CREATE TABLE deliveries (chain TEXT NOT NULL, cycle INTEGER NOT NULL, item TEXT NOT NULL,   -- full entry id or question id
  content_hash TEXT NOT NULL,          -- entry: entries.content_hash; question: sha256(questions.text)
  form TEXT NOT NULL CHECK (form IN ('full','line','notice','question')),   -- 5.2
  hook TEXT NOT NULL CHECK (hook IN ('start','prompt')), receipt TEXT NOT NULL, ts TEXT NOT NULL,
  PRIMARY KEY (chain, cycle, item, content_hash));
CREATE TABLE receipts (id TEXT PRIMARY KEY, ts TEXT NOT NULL, hook TEXT NOT NULL CHECK (hook IN ('start','prompt')),
  source TEXT, sid TEXT NOT NULL, chain TEXT NOT NULL, cycle INTEGER NOT NULL, project_id INTEGER,
  bytes INTEGER NOT NULL, step INTEGER,                          -- start block: last adaptive step run (5.2)
  items TEXT NOT NULL,                                           -- JSON [[item, form, status, priority, project_id], …]
  scope TEXT NOT NULL,                                           -- JSON array: the chain's scope set at build time
  md TEXT NOT NULL DEFAULT '[]',                                 -- JSON array: project ids whose md section the session loads (5.2)
  sha256 TEXT NOT NULL, marker TEXT NOT NULL);                   -- sha256 of the printed block; marker 2.2

CREATE TABLE jobs (id TEXT PRIMARY KEY,
  type TEXT NOT NULL CHECK (type IN ('distill','scan','index_words','index_meaning','embed_entries','guard_line','chain_repair','export')),
  project_id INTEGER, sid TEXT, trigger TEXT NOT NULL,           -- JSON array of triggers (7.7)
  status TEXT NOT NULL CHECK (status IN ('queued','running','done','failed','dropped')),
  window_from INTEGER, window_to INTEGER, attempts INTEGER NOT NULL DEFAULT 0, lease_until TEXT, pid INTEGER,
  not_before TEXT, calls INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, started_at TEXT, ended_at TEXT,
  tokens_in INTEGER, tokens_out INTEGER, cost_usd REAL, result TEXT);
CREATE INDEX jobs_claim ON jobs(status, type, not_before);
CREATE TABLE cap_days (day TEXT PRIMARY KEY, calls INTEGER NOT NULL, tokens INTEGER NOT NULL);   -- 7.6

CREATE TABLE key_moments (sid TEXT NOT NULL, tool_use_id TEXT NOT NULL, ts TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('commit','pr','build_fail','guard')), detail TEXT NOT NULL,
  PRIMARY KEY (tool_use_id));  -- sid = the first session that saw it
CREATE TABLE guard_blocks (tool_use_id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, tool TEXT NOT NULL, guard TEXT NOT NULL,
  reason TEXT NOT NULL, shape TEXT NOT NULL, alternative TEXT, sid TEXT NOT NULL, agent_id TEXT, ts TEXT NOT NULL);

CREATE TABLE pane_actions (id TEXT PRIMARY KEY, ts TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL,
  args TEXT,                             -- --value (11.2)
  before TEXT NOT NULL, after TEXT NOT NULL,   -- JSON: each touched row's fields and content_hash, before and after
  undone_by TEXT);                       -- pane action id of the undo
CREATE TABLE md_files (path TEXT PRIMARY KEY, project_id INTEGER NOT NULL, sha256 TEXT, synced_at TEXT,
  state TEXT NOT NULL CHECK (state IN ('ok','markers_bad','write_failed','scratch_guard')));   -- 10.4
`
