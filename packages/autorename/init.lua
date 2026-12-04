return function(opts)
  local t = require("tuse")
  -- The session API is read-only. Preserve generated /resume titles when the
  -- core replaces a snapshot, even if the first snapshot arrives after the hook.
  local function sql(query)
    local r = t.host.sh([[sqlite3 -batch -cmd '.timeout 5000' "$DB" "$QUERY"]], {env = {DB = t.paths.db, QUERY = query}})
    assert(r.ok, r.out)
    return r.out
  end
  local function initialize()
    sql([[CREATE TABLE IF NOT EXISTS tuse_autorename(id INTEGER PRIMARY KEY, title TEXT NOT NULL);
  CREATE TRIGGER IF NOT EXISTS tuse_autorename_snapshot AFTER INSERT ON snapshots
  WHEN EXISTS (SELECT 1 FROM tuse_autorename WHERE id = NEW.session_id)
  BEGIN UPDATE snapshots SET title = (SELECT title FROM tuse_autorename WHERE id = NEW.session_id)
  WHERE session_id = NEW.session_id; END;]])
  end
  local seen = {}
  t.on("user_message", function(e)
    local id = assert(math.tointeger(t.session.id))
    if seen[id] or t.session.resumed then return end
    initialize()
    seen[id] = true
    if sql(("SELECT 1 FROM tuse_autorename WHERE id = %d"):format(id)):match("1") then return end
    local text = e.input:sub(1, (utf8.offset(e.input, 4001) or #e.input + 1) - 1)
    local title = t.llm(opts.provider or t.session.provider, opts.model or t.session.model, opts.effort or "low",
      "Give this message a short title in its language. Reply with only the title.\n\n" .. text)
    title = title:gsub("[%s%c]+", " "):match("^%s*(.-)%s*$")
    if title == "" then return end
    title = title:sub(1, (utf8.offset(title, 81) or #title + 1) - 1):gsub("'", "''")
    sql(("BEGIN; INSERT OR REPLACE INTO tuse_autorename VALUES (%d, '%s'); UPDATE snapshots SET title = '%s' WHERE session_id = %d; COMMIT;"):format(id, title, title, id))
  end)
end
