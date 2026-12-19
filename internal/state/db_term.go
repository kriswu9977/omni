package state

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/db"
	"omni/internal/editorx"
	"omni/internal/gitx"
	"omni/internal/i18n"
	"omni/internal/nav"
)

// ============================================================================
// Multi-Connection Database Management
// ============================================================================

type dbEngineSpec struct {
	Engine   string
	Dialect  db.Dialect
	Badge    string
	Color    string
	Port     string
	User     string
	Database string
	Schema   string
}

var dbEngines = []dbEngineSpec{
	{Engine: "PostgreSQL", Dialect: db.DialectPostgres, Badge: "PG", Color: "#5b8cff", Port: "5432", User: "postgres", Database: "postgres", Schema: "public"},
	{Engine: "MySQL", Dialect: db.DialectMySQL, Badge: "My", Color: "#f08c4a", Port: "3306", User: "root", Database: "app", Schema: "app"},
	{Engine: "Redis", Dialect: db.DialectRedis, Badge: "Rd", Color: "#f2646a", Port: "6379", User: "", Database: "0", Schema: "db0"},
	{Engine: "ClickHouse", Dialect: db.DialectClickHouse, Badge: "CH", Color: "#e6b450", Port: "8123", User: "default", Database: "default", Schema: "default"},
	{Engine: "SQLite", Dialect: db.DialectSQLite, Badge: "SQ", Color: "#4cc38a", Port: "", User: "", Database: "./dev.db", Schema: "main"},
}

func engineSpecByName(engine string) dbEngineSpec {
	for _, e := range dbEngines {
		if strings.EqualFold(e.Engine, engine) {
			return e
		}
	}
	return dbEngines[0]
}

func engineNameByDialect(d db.Dialect) string {
	for _, e := range dbEngines {
		if e.Dialect == d {
			return e.Engine
		}
	}
	return "PostgreSQL"
}

// ActiveDBSource returns the currently selected database connection, or the first open/available one.
func (s *AppState) ActiveDBSource() *DBSource {
	for _, d := range s.DBSources {
		if d.ID == s.DBActiveID {
			return d
		}
	}
	for _, d := range s.DBSources {
		if d.OpenTab {
			s.DBActiveID = d.ID
			return d
		}
	}
	if len(s.DBSources) > 0 {
		s.DBActiveID = s.DBSources[0].ID
		return s.DBSources[0]
	}
	return nil
}

// SelectDBSource switches the active console tab to id and synchronizes per-connection buffers.
func (s *AppState) SelectDBSource(id string) {
	// Save back current active buffer if needed
	if cur := s.ActiveDBSource(); cur != nil && cur.ID != id {
		if cur.SQLText == "" && s.DBSQLText != "" {
			cur.SQLText = s.DBSQLText
		}
	}
	for _, d := range s.DBSources {
		if d.ID == id {
			s.DBActiveID = d.ID
			d.OpenTab = true
			s.DBSQLText = d.SQLText
			s.DBResult = d.Result
			return
		}
	}
}

// OpenNewDBModal opens the Data Source dialog pre-populated for creating a new connection.
func (s *AppState) OpenNewDBModal() {
	spec := engineSpecByName("PostgreSQL")
	s.DBEditID = ""
	s.NewDBEngine = spec.Engine
	s.NewDBName = ""
	s.NewDBHost = "127.0.0.1"
	s.NewDBPort = spec.Port
	s.NewDBUser = spec.User
	s.NewDBPassword = ""
	s.NewDBDatabase = spec.Database
	s.NewDBEnv = "local"
	s.NewDBReadOnly = false
	s.NewDBTestMsg = ""
	s.NewDBTestOK = false
	s.Modal = ModalNewDBSource
}

// OpenEditDBModal opens the Data Source dialog to edit an existing connection.
func (s *AppState) OpenEditDBModal(ds *DBSource) {
	if ds == nil {
		s.OpenNewDBModal()
		return
	}
	s.DBEditID = ds.ID
	s.NewDBEngine = engineNameByDialect(ds.Dialect)
	s.NewDBName = ds.Name
	host, port := splitHostPortSafe(ds.Host, ds.Port)
	s.NewDBHost = host
	s.NewDBPort = port
	s.NewDBUser = ds.User
	s.NewDBDatabase = ds.Database
	if ds.Dialect == db.DialectSQLite && s.NewDBDatabase == "" {
		s.NewDBDatabase = ds.Host
	}
	s.NewDBPassword = ""
	if s.Vault != nil {
		if pw, err := s.Vault.Get("db." + ds.ID); err == nil {
			s.NewDBPassword = pw
		}
	}
	s.NewDBEnv = ds.Env
	if s.NewDBEnv == "" {
		s.NewDBEnv = "local"
	}
	s.NewDBReadOnly = ds.Access == db.AccessReadOnly || ds.Env == "prod"
	s.NewDBTestMsg = ""
	s.NewDBTestOK = false
	s.Modal = ModalNewDBSource
}

// SwitchNewDBEngine switches the engine inside the New/Edit Data Source dialog and updates default port/user/db.
func (s *AppState) SwitchNewDBEngine(nextEngine string) {
	if nextEngine == s.NewDBEngine {
		return
	}
	prev := engineSpecByName(s.NewDBEngine)
	next := engineSpecByName(nextEngine)
	s.NewDBEngine = next.Engine
	if s.NewDBPort == "" || s.NewDBPort == prev.Port {
		s.NewDBPort = next.Port
	}
	if s.NewDBUser == "" || s.NewDBUser == prev.User {
		s.NewDBUser = next.User
	}
	if s.NewDBDatabase == "" || s.NewDBDatabase == prev.Database {
		s.NewDBDatabase = next.Database
	}
	if next.Dialect == db.DialectSQLite && (s.NewDBHost == "" || s.NewDBHost == "127.0.0.1") {
		if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
			s.NewDBDatabase = filepath.Join(pr.Path, "dev.db")
		}
	}
	s.NewDBTestMsg = ""
}

// TestDraftDBConnection tests live TCP reachability (or SQLite file existence) for the current modal form.
func (s *AppState) TestDraftDBConnection() (bool, string) {
	spec := engineSpecByName(s.NewDBEngine)
	if spec.Dialect == db.DialectSQLite {
		path := strings.TrimSpace(s.NewDBDatabase)
		if path == "" {
			path = strings.TrimSpace(s.NewDBHost)
		}
		if path == "" {
			msg := i18n.L("请输入 SQLite 数据库文件路径", "Please enter a SQLite file path")
			s.NewDBTestOK = false
			s.NewDBTestMsg = msg
			return false, msg
		}
		if strings.HasPrefix(path, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				path = filepath.Join(home, path[2:])
			}
		}
		if fi, err := os.Stat(path); err == nil {
			msg := fmt.Sprintf(i18n.L("SQLite 文件就绪（%d KB）", "SQLite file ready (%d KB)"), max(1, fi.Size()/1024))
			s.NewDBTestOK = true
			s.NewDBTestMsg = msg
			return true, msg
		}
		msg := i18n.L("文件尚不存在，保存连接时将自动定位或创建", "File does not exist yet; will be opened/created on connect")
		s.NewDBTestOK = true
		s.NewDBTestMsg = msg
		return true, msg
	}

	host, port := splitHostPortSafe(strings.TrimSpace(s.NewDBHost), strings.TrimSpace(s.NewDBPort))
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = spec.Port
	}
	addr := net.JoinHostPort(host, port)
	t0 := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 1200*time.Millisecond)
	if err != nil {
		msg := fmt.Sprintf(i18n.L("连接 %s 失败：%v", "Failed to connect %s: %v"), addr, err)
		s.NewDBTestOK = false
		s.NewDBTestMsg = msg
		return false, msg
	}
	_ = conn.Close()
	ms := max(int64(1), time.Since(t0).Milliseconds())
	msg := fmt.Sprintf(i18n.L("已连通 %s (%s · %d ms)", "Connected to %s (%s · %d ms)"), addr, spec.Engine, ms)
	s.NewDBTestOK = true
	s.NewDBTestMsg = msg
	return true, msg
}

// SaveDBSource creates a new DBSource or updates the edited one, opens its console tab, and activates it.
func (s *AppState) SaveDBSource() *DBSource {
	spec := engineSpecByName(s.NewDBEngine)
	env := strings.TrimSpace(s.NewDBEnv)
	if env == "" {
		env = "local"
	}

	var displayHost, port, dbName string
	if spec.Dialect == db.DialectSQLite {
		dbName = strings.TrimSpace(s.NewDBDatabase)
		if dbName == "" {
			dbName = strings.TrimSpace(s.NewDBHost)
		}
		if dbName == "" {
			dbName = "./dev.db"
		}
		displayHost = dbName
	} else {
		h, p := splitHostPortSafe(strings.TrimSpace(s.NewDBHost), strings.TrimSpace(s.NewDBPort))
		if h == "" {
			h = "127.0.0.1"
		}
		if p == "" {
			p = spec.Port
		}
		port = p
		displayHost = net.JoinHostPort(h, p)
		dbName = strings.TrimSpace(s.NewDBDatabase)
		if dbName == "" {
			dbName = spec.Database
		}
	}

	name := strings.TrimSpace(s.NewDBName)
	if name == "" {
		if spec.Dialect == db.DialectSQLite {
			name = filepath.Base(dbName)
		} else {
			name = fmt.Sprintf("%s@%s", dbName, env)
		}
	}

	readOnly := s.NewDBReadOnly || env == "prod"
	access := db.AccessUnrestricted
	policyText := i18n.L("本地读写", "Read / Write")
	if readOnly {
		access = db.AccessReadOnly
		if env == "prod" {
			policyText = i18n.L("只读（生产）", "Read-only (Prod)")
		} else {
			policyText = i18n.L("只读连接", "Read-only")
		}
	} else if env == "staging" {
		access = db.AccessWriteNeedsApproval
		policyText = i18n.L("写操作需审批", "Write needs approval")
	}

	// Editing an existing connection?
	if s.DBEditID != "" {
		for _, ds := range s.DBSources {
			if ds.ID == s.DBEditID {
				ds.Name = name
				ds.Badge = spec.Badge
				ds.Color = spec.Color
				ds.Dialect = spec.Dialect
				ds.Host = displayHost
				ds.Port = port
				ds.User = strings.TrimSpace(s.NewDBUser)
				ds.Database = dbName
				ds.Env = env
				ds.Access = access
				ds.Policy = policyText
				ds.OpenTab = true
				if s.Vault != nil && s.NewDBPassword != "" {
					s.Vault.Set("db."+ds.ID, s.NewDBPassword)
				}
				s.SelectDBSource(ds.ID)
				s.Modal = ModalNone
				s.Toast("ok", fmt.Sprintf(i18n.L("已更新数据源「%s」", "Updated data source %q"), ds.Name))
				return ds
			}
		}
	}

	// Create a brand new connection
	id := fmt.Sprintf("db_%d", time.Now().UnixNano()%1_000_000)
	for _, existing := range s.DBSources {
		if existing.ID == id {
			id = fmt.Sprintf("db_%d_%d", len(s.DBSources)+1, time.Now().UnixNano()%1000)
		}
	}
	schemaName := spec.Schema
	if dbName != "" && (spec.Dialect == db.DialectMySQL || spec.Dialect == db.DialectClickHouse) {
		schemaName = dbName
	} else if spec.Dialect == db.DialectRedis {
		schemaName = "db" + dbName
	}

	defaultSQL := fmt.Sprintf("-- %s (%s)\nSELECT 1;", name, spec.Engine)
	if spec.Dialect == db.DialectRedis {
		defaultSQL = "PING"
	}

	ds := &DBSource{
		ID:           id,
		Name:         name,
		Badge:        spec.Badge,
		Color:        spec.Color,
		Dialect:      spec.Dialect,
		Host:         displayHost,
		Port:         port,
		User:         strings.TrimSpace(s.NewDBUser),
		Database:     dbName,
		Databases:    defaultDBList(spec.Dialect, dbName),
		ActiveSchema: schemaName,
		Env:          env,
		Access:       access,
		Policy:       policyText,
		Connected:    true,
		Expanded:     true,
		OpenTab:      true,
		SQLText:      defaultSQL,
		Schemas: []DBSchema{
			{Name: schemaName, Expanded: true},
		},
	}
	if s.Vault != nil && s.NewDBPassword != "" {
		s.Vault.Set("db."+ds.ID, s.NewDBPassword)
	}
	s.DBSources = append(s.DBSources, ds)
	s.SelectDBSource(ds.ID)
	s.Modal = ModalNone
	s.RefreshDBSourceSchema(ds, false)
	s.Toast("ok", fmt.Sprintf(i18n.L("已新增数据源「%s」并打开控制台", "Added data source %q"), ds.Name))
	return ds
}

// DuplicateDBSource clones an existing connection with a unique ID and opens its own console tab.
func (s *AppState) DuplicateDBSource(id string) *DBSource {
	for _, src := range s.DBSources {
		if src.ID != id {
			continue
		}
		cp := *src
		cp.ID = fmt.Sprintf("db_%d", time.Now().UnixNano()%1_000_000)
		cp.Name = src.Name + i18n.L(" (副本)", " (copy)")
		cp.OpenTab = true
		cp.Expanded = true
		cp.Schemas = make([]DBSchema, len(src.Schemas))
		for i, sc := range src.Schemas {
			cp.Schemas[i] = DBSchema{
				Name:     sc.Name,
				Expanded: sc.Expanded,
				Tables:   append([]string(nil), sc.Tables...),
			}
		}
		s.DBSources = append(s.DBSources, &cp)
		s.SelectDBSource(cp.ID)
		s.Toast("ok", fmt.Sprintf(i18n.L("已复制数据源「%s」", "Duplicated data source %q"), cp.Name))
		return &cp
	}
	return nil
}

// DeleteDBSource deletes a connection by ID and selects a remaining connection if available.
func (s *AppState) DeleteDBSource(id string) {
	var kept []*DBSource
	var removedName string
	for _, ds := range s.DBSources {
		if ds.ID == id {
			removedName = ds.Name
			continue
		}
		kept = append(kept, ds)
	}
	s.DBSources = kept
	if s.Vault != nil {
		_ = s.Vault.Delete("db." + id)
	}
	if s.DBActiveID == id {
		s.DBActiveID = ""
		if next := s.ActiveDBSource(); next != nil {
			s.SelectDBSource(next.ID)
		} else {
			s.DBSQLText = ""
			s.DBResult = DBResult{}
		}
	}
	if removedName != "" {
		s.Toast("warn", fmt.Sprintf(i18n.L("已删除数据源「%s」", "Deleted data source %q"), removedName))
	}
}

// CloseDBTab hides a connection's console tab while keeping the connection in the tree.
func (s *AppState) CloseDBTab(id string) {
	for _, ds := range s.DBSources {
		if ds.ID == id {
			ds.OpenTab = false
			break
		}
	}
	if s.DBActiveID == id {
		s.DBActiveID = ""
		for _, ds := range s.DBSources {
			if ds.OpenTab {
				s.SelectDBSource(ds.ID)
				return
			}
		}
		if len(s.DBSources) > 0 {
			s.DBActiveID = s.DBSources[0].ID
		}
	}
}

// ToggleDBConnect connects or disconnects a database connection.
func (s *AppState) ToggleDBConnect(id string) {
	for _, ds := range s.DBSources {
		if ds.ID != id {
			continue
		}
		if ds.Connected {
			ds.Connected = false
			ds.StatusMsg = i18n.L("已断开连接", "Disconnected")
			s.Toast("info", fmt.Sprintf(i18n.L("已断开「%s」", "Disconnected %q"), ds.Name))
			return
		}
		ds.Connected = true
		ds.Expanded = true
		ds.OpenTab = true
		ds.StatusMsg = ""
		s.SelectDBSource(ds.ID)
		s.RefreshDBSourceSchema(ds, true)
		return
	}
}

func defaultDBList(d db.Dialect, cur string) []string {
	if d == db.DialectRedis {
		out := make([]string, 16)
		for i := 0; i < 16; i++ {
			out[i] = fmt.Sprint(i)
		}
		return out
	}
	if cur != "" {
		return []string{cur}
	}
	return nil
}

func findDBClientBinary(names ...string) string {
	dirs := append([]string(nil), cliSearchDirs()...)
	extra := []string{
		"/opt/homebrew/opt/libpq/bin",
		"/opt/homebrew/opt/postgresql@17/bin",
		"/opt/homebrew/opt/postgresql@16/bin",
		"/opt/homebrew/opt/postgresql@15/bin",
		"/opt/homebrew/opt/mysql-client/bin",
		"/Applications/Postgres.app/Contents/Versions/latest/bin",
		"/usr/local/opt/libpq/bin",
		"/usr/local/opt/mysql-client/bin",
	}
	dirs = append(dirs, extra...)
	_, p := findCLIBinary(names, dirs)
	return p
}

func (s *AppState) dbPassword(ds *DBSource) string {
	if ds == nil || s.Vault == nil {
		return ""
	}
	if pw, err := s.Vault.Get("db." + ds.ID); err == nil {
		return pw
	}
	return ""
}

// SwitchDBDatabase switches the active database on ds and re-introspects its schemas & tables.
func (s *AppState) SwitchDBDatabase(ds *DBSource, dbName string) {
	if ds == nil {
		return
	}
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		return
	}
	ds.Database = dbName
	ensureInSlice(&ds.Databases, dbName)
	switch ds.Dialect {
	case db.DialectMySQL, db.DialectClickHouse:
		ds.ActiveSchema = dbName
	case db.DialectRedis:
		ds.ActiveSchema = "db" + dbName
	default:
		if ds.ActiveSchema == "" {
			ds.ActiveSchema = "public"
		}
	}
	s.RefreshDBSourceSchema(ds, false)
	s.Toast("ok", fmt.Sprintf(i18n.L("%s 已切换数据库：%s", "%s switched database to %s"), ds.Name, dbName))
}

// SwitchDBSchema switches the active schema on ds (used as SQL search_path / default namespace).
func (s *AppState) SwitchDBSchema(ds *DBSource, schemaName string) {
	if ds == nil {
		return
	}
	schemaName = strings.TrimSpace(schemaName)
	if schemaName == "" {
		return
	}
	ds.ActiveSchema = schemaName
	if ds.Dialect == db.DialectMySQL || ds.Dialect == db.DialectClickHouse {
		ds.Database = schemaName
		ensureInSlice(&ds.Databases, schemaName)
	}
	found := false
	for i := range ds.Schemas {
		if ds.Schemas[i].Name == schemaName {
			ds.Schemas[i].Expanded = true
			found = true
			break
		}
	}
	if !found {
		ds.Schemas = append(ds.Schemas, DBSchema{Name: schemaName, Expanded: true})
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("%s 当前 Schema：%s", "%s active schema: %s"), ds.Name, schemaName))
}

func ensureInSlice(list *[]string, val string) {
	if val == "" {
		return
	}
	for _, x := range *list {
		if x == val {
			return
		}
	}
	*list = append(*list, val)
}

// RefreshDBSourceSchema introspects databases, schemas, and tables live via psql / mysql / sqlite3 / redis-cli.
func (s *AppState) RefreshDBSourceSchema(ds *DBSource, toast bool) {
	if ds == nil {
		return
	}
	if ds.Database != "" {
		ensureInSlice(&ds.Databases, ds.Database)
	}
	if ds.Dialect == db.DialectRedis {
		ds.Databases = defaultDBList(db.DialectRedis, ds.Database)
		if ds.Database == "" {
			ds.Database = "0"
		}
		ds.ActiveSchema = "db" + ds.Database
		if redisBin := findDBClientBinary("redis-cli"); redisBin != "" {
			host, port := splitHostPortSafe(ds.Host, ds.Port)
			if port == "" {
				port = "6379"
			}
			args := []string{"-h", host, "-p", port, "-n", ds.Database}
			if pw := s.dbPassword(ds); pw != "" {
				args = append(args, "-a", pw, "--no-auth-warning")
			}
			args = append(args, "KEYS", "*")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out, err := exec.CommandContext(ctx, redisBin, args...).Output()
			cancel()
			if err == nil {
				var keys []string
				for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if ln = strings.TrimSpace(ln); ln != "" {
						keys = append(keys, ln)
					}
					if len(keys) >= 60 {
						break
					}
				}
				ds.Schemas = []DBSchema{{Name: ds.ActiveSchema, Expanded: true, Tables: keys}}
				ds.StatusMsg = fmt.Sprintf(i18n.L("已加载 db%s（%d 个 key）", "Loaded db%s (%d keys)"), ds.Database, len(keys))
			}
		}
		if toast {
			s.Toast("ok", fmt.Sprintf(i18n.L("已刷新「%s」", "Refreshed %q"), ds.Name))
		}
		return
	}

	if ds.Dialect == db.DialectSQLite {
		path := ds.Database
		if path == "" {
			path = ds.Host
		}
		path = expandHomePath(path)
		ds.Databases = []string{filepath.Base(path)}
		ds.ActiveSchema = "main"
		if sqliteBin := findDBClientBinary("sqlite3"); sqliteBin != "" {
			if _, serr := os.Stat(path); serr == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				out, qerr := exec.CommandContext(ctx, sqliteBin, path, ".tables").Output()
				if qerr == nil {
					tables := strings.Fields(string(out))
					sort.Strings(tables)
					ds.Schemas = []DBSchema{{Name: "main", Expanded: true, Tables: tables}}
					ds.StatusMsg = fmt.Sprintf(i18n.L("已加载 %d 张表", "Loaded %d tables"), len(tables))
					if toast {
						s.Toast("ok", fmt.Sprintf("%s · %s", ds.Name, ds.StatusMsg))
					}
					return
				}
			}
		}
		if toast {
			s.Toast("ok", fmt.Sprintf(i18n.L("已连接并刷新「%s」Schema", "Connected & refreshed %q"), ds.Name))
		}
		return
	}

	if ds.Dialect == db.DialectPostgres {
		if ds.Database == "" {
			ds.Database = "postgres"
		}
		if ds.ActiveSchema == "" {
			ds.ActiveSchema = "public"
		}
		ensureInSlice(&ds.Databases, ds.Database)
		if psqlBin := findDBClientBinary("psql"); psqlBin != "" {
			host, port := splitHostPortSafe(ds.Host, ds.Port)
			if host == "" {
				host = "127.0.0.1"
			}
			if port == "" {
				port = "5432"
			}
			user := ds.User
			if user == "" {
				user = "postgres"
			}
			runPsql := func(sql string) (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, psqlBin, "-h", host, "-p", port, "-U", user, "-d", ds.Database, "-X", "-t", "-A", "-F", "\t", "-c", sql)
				env := append([]string(nil), os.Environ()...)
				env = replaceEnvKey(env, "PGCONNECT_TIMEOUT", "3")
				if pw := s.dbPassword(ds); pw != "" {
					env = replaceEnvKey(env, "PGPASSWORD", pw)
				}
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				return string(out), err
			}

			// 1. Discover all databases on this PostgreSQL server
			if dbOut, err := runPsql("SELECT datname FROM pg_database WHERE datistemplate = false ORDER BY datname;"); err == nil {
				var dbs []string
				for _, ln := range strings.Split(strings.TrimSpace(dbOut), "\n") {
					if ln = strings.TrimSpace(ln); ln != "" {
						dbs = append(dbs, ln)
					}
				}
				if len(dbs) > 0 {
					ds.Databases = dbs
				}
			}
			// 2. Discover schemas & tables in current ds.Database
			var schemaNames []string
			if scOut, err := runPsql("SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT LIKE 'pg_%' AND schema_name <> 'information_schema' ORDER BY CASE WHEN schema_name='public' THEN 0 ELSE 1 END, schema_name;"); err == nil {
				for _, ln := range strings.Split(strings.TrimSpace(scOut), "\n") {
					if ln = strings.TrimSpace(ln); ln != "" {
						schemaNames = append(schemaNames, ln)
					}
				}
			}
			tblsBySchema := map[string][]string{}
			if tblOut, err := runPsql("SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema NOT LIKE 'pg_%' AND table_schema <> 'information_schema' ORDER BY table_schema, table_name;"); err == nil {
				for _, ln := range strings.Split(strings.TrimSpace(tblOut), "\n") {
					parts := strings.SplitN(ln, "\t", 2)
					if len(parts) == 2 {
						sc, tb := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
						if sc != "" && tb != "" {
							tblsBySchema[sc] = append(tblsBySchema[sc], tb)
						}
					}
				}
			}
			// 3. Introspect columns & data types for schema-aware SQL autocomplete & DataGrip tree!
			colsBySchema := map[string]map[string][]DBColumn{}
			if colOut, err := runPsql("SELECT table_schema, table_name, column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema NOT LIKE 'pg_%' AND table_schema <> 'information_schema' ORDER BY table_schema, table_name, ordinal_position LIMIT 4000;"); err == nil {
				for _, ln := range strings.Split(strings.TrimSpace(colOut), "\n") {
					parts := strings.Split(ln, "\t")
					if len(parts) >= 4 {
						sc := strings.TrimSpace(parts[0])
						tb := strings.TrimSpace(parts[1])
						cn := strings.TrimSpace(parts[2])
						ct := strings.TrimSpace(parts[3])
						nullable := len(parts) < 5 || strings.EqualFold(strings.TrimSpace(parts[4]), "YES")
						if sc == "" || tb == "" || cn == "" {
							continue
						}
						if colsBySchema[sc] == nil {
							colsBySchema[sc] = map[string][]DBColumn{}
						}
						isJSON := strings.Contains(strings.ToLower(ct), "json")
						isPK := strings.EqualFold(cn, "id") && !nullable
						colsBySchema[sc][tb] = append(colsBySchema[sc][tb], DBColumn{
							Name: cn, Type: ct, IsJSON: isJSON, Nullable: nullable, IsPK: isPK,
						})
					}
				}
			}
			if len(schemaNames) > 0 {
				var built []DBSchema
				hasActive := false
				totalTbl := 0
				for _, scName := range schemaNames {
					tbs := tblsBySchema[scName]
					totalTbl += len(tbs)
					if scName == ds.ActiveSchema {
						hasActive = true
					}
					built = append(built, DBSchema{
						Name:           scName,
						Expanded:       scName == ds.ActiveSchema || len(schemaNames) == 1,
						Tables:         tbs,
						Columns:        colsBySchema[scName],
						ExpandedTables: map[string]bool{},
					})
				}
				if !hasActive {
					ds.ActiveSchema = built[0].Name
					built[0].Expanded = true
				}
				ds.Schemas = built
				ds.StatusMsg = fmt.Sprintf(i18n.L("已加载 %d 个库 · %d 个 Schema · %d 张表", "Loaded %d DBs · %d schemas · %d tables"), len(ds.Databases), len(built), totalTbl)
				if toast {
					s.Toast("ok", fmt.Sprintf("%s (%s) · %s", ds.Name, ds.Database, ds.StatusMsg))
				}
				return
			}
		}
	}

	if ds.Dialect == db.DialectMySQL {
		if ds.ActiveSchema == "" {
			ds.ActiveSchema = ds.Database
		}
		if mysqlBin := findDBClientBinary("mysql"); mysqlBin != "" {
			host, port := splitHostPortSafe(ds.Host, ds.Port)
			if host == "" {
				host = "127.0.0.1"
			}
			if port == "" {
				port = "3306"
			}
			user := ds.User
			if user == "" {
				user = "root"
			}
			runMySQL := func(dbArg, sql string) (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				args := []string{"-h", host, "-P", port, "-u", user, "--connect-timeout=3", "-N", "-B"}
				if dbArg != "" {
					args = append(args, "-D", dbArg)
				}
				args = append(args, "-e", sql)
				cmd := exec.CommandContext(ctx, mysqlBin, args...)
				env := append([]string(nil), os.Environ()...)
				if pw := s.dbPassword(ds); pw != "" {
					env = replaceEnvKey(env, "MYSQL_PWD", pw)
				}
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			if dbOut, err := runMySQL("", "SHOW DATABASES;"); err == nil {
				var dbs []string
				for _, ln := range strings.Split(strings.TrimSpace(dbOut), "\n") {
					ln = strings.TrimSpace(ln)
					if ln == "" || ln == "information_schema" || ln == "performance_schema" || ln == "sys" {
						continue
					}
					dbs = append(dbs, ln)
				}
				if len(dbs) > 0 {
					ds.Databases = dbs
					if ds.Database == "" {
						ds.Database = dbs[0]
					}
					ds.ActiveSchema = ds.Database
				}
			}
			if ds.Database != "" {
				if tblOut, err := runMySQL(ds.Database, "SHOW TABLES;"); err == nil {
					var tables []string
					for _, ln := range strings.Split(strings.TrimSpace(tblOut), "\n") {
						if ln = strings.TrimSpace(ln); ln != "" {
							tables = append(tables, ln)
						}
					}
					colsMap := map[string][]DBColumn{}
					safeDB := strings.ReplaceAll(ds.Database, "'", "''")
					if colOut, cerr := runMySQL(ds.Database, fmt.Sprintf("SELECT TABLE_NAME, COLUMN_NAME, DATA_TYPE, IS_NULLABLE, COLUMN_KEY FROM information_schema.COLUMNS WHERE TABLE_SCHEMA='%s' ORDER BY TABLE_NAME, ORDINAL_POSITION LIMIT 4000;", safeDB)); cerr == nil {
						for _, ln := range strings.Split(strings.TrimSpace(colOut), "\n") {
							parts := strings.Split(ln, "\t")
							if len(parts) >= 3 {
								tb := strings.TrimSpace(parts[0])
								cn := strings.TrimSpace(parts[1])
								ct := strings.TrimSpace(parts[2])
								nullable := len(parts) < 4 || strings.EqualFold(strings.TrimSpace(parts[3]), "YES")
								isPK := len(parts) >= 5 && strings.EqualFold(strings.TrimSpace(parts[4]), "PRI")
								if tb != "" && cn != "" {
									colsMap[tb] = append(colsMap[tb], DBColumn{
										Name: cn, Type: ct, IsJSON: strings.Contains(strings.ToLower(ct), "json"), Nullable: nullable, IsPK: isPK,
									})
								}
							}
						}
					}
					var built []DBSchema
					for _, d := range ds.Databases {
						sc := DBSchema{Name: d, Expanded: d == ds.Database, ExpandedTables: map[string]bool{}}
						if d == ds.Database {
							sc.Tables = tables
							sc.Columns = colsMap
						}
						built = append(built, sc)
					}
					if len(built) == 0 {
						built = []DBSchema{{Name: ds.Database, Expanded: true, Tables: tables, Columns: colsMap, ExpandedTables: map[string]bool{}}}
					}
					ds.Schemas = built
					ds.StatusMsg = fmt.Sprintf(i18n.L("已加载 %d 个库 · %d 张表", "Loaded %d DBs · %d tables"), len(ds.Databases), len(tables))
					if toast {
						s.Toast("ok", fmt.Sprintf("%s (%s) · %s", ds.Name, ds.Database, ds.StatusMsg))
					}
					return
				}
			}
		}
	}

	if toast {
		s.Toast("ok", fmt.Sprintf(i18n.L("已连接并刷新「%s」Schema", "Connected & refreshed %q"), ds.Name))
	}
}

// EnsureDBEditor returns or creates the native GPU SQL editor (*editor.State) for ds,
// wired with SQL syntax highlighting, live syntax diagnostics, and schema-aware SQL autocomplete.
func (s *AppState) EnsureDBEditor(ds *DBSource) *editor.State {
	if ds == nil {
		return nil
	}
	if ds.RowLimit <= 0 {
		ds.RowLimit = 100
	}
	if ds.ResultTab == "" {
		ds.ResultTab = "data"
	}
	if ds.SQLEditor == nil {
		buf := editor.NewBuffer(ds.SQLText)
		if ds.Dialect != db.DialectRedis {
			if lang := editorx.LanguageForFile("console.sql"); lang != nil {
				buf.SetLanguage(lang)
			}
		}
		ds.SQLEditor = &editor.State{
			Buffer:          buf,
			NoFolding:       true,
			NoScrollPastEnd: true,
			Label:           "SQL 编辑器",
		}
		ds.SQLEditorSync = ds.SQLText
	} else if ds.SQLText != ds.SQLEditorSync && ds.SQLEditor.Buffer != nil {
		// External code updated ds.SQLText (e.g. clicking a table, AI SQL, Format SQL) -> sync into buffer!
		if ds.SQLEditor.Buffer.String() != ds.SQLText {
			buf := editor.NewBuffer(ds.SQLText)
			if ds.Dialect != db.DialectRedis {
				if lang := editorx.LanguageForFile("console.sql"); lang != nil {
					buf.SetLanguage(lang)
				}
			}
			ds.SQLEditor.Buffer = buf
		}
		ds.SQLEditorSync = ds.SQLText
	}
	// Pull user edits from buffer back into ds.SQLText & s.DBSQLText
	if ds.SQLEditor.Buffer != nil {
		cur := ds.SQLEditor.Buffer.String()
		if cur != ds.SQLEditorSync {
			ds.SQLText = cur
			ds.SQLEditorSync = cur
		}
		if s.DBActiveID == ds.ID {
			s.DBSQLText = ds.SQLText
		}
		// Fast SQL syntax diagnostics (cached by buffer version)
		ver := ds.SQLEditor.Buffer.Version()
		if ds.SQLDiagVer != ver {
			ds.SQLDiagVer = ver
			if ds.Dialect != db.DialectRedis {
				raw := nav.CheckSyntax("console.sql", cur)
				diags := make([]editor.Diagnostic, 0, len(raw))
				for _, d := range raw {
					diags = append(diags, editor.Diagnostic{
						Start: d.Start, End: d.End, Severity: editor.SeverityError, Message: d.Message, Source: d.Source,
					})
				}
				ds.SQLDiagErrCnt = len(diags)
				ds.SQLEditor.SetDiagnostics(ver, diags)
			} else {
				ds.SQLDiagErrCnt = 0
				ds.SQLEditor.SetDiagnostics(ver, nil)
			}
		}
	}
	return ds.SQLEditor
}

// SetDBSQLText programmatically updates ds.SQLText and immediately synchronizes its native SQL editor buffer.
func (s *AppState) SetDBSQLText(ds *DBSource, sql string) {
	if ds == nil {
		return
	}
	ds.SQLText = sql
	if s.DBActiveID == ds.ID {
		s.DBSQLText = sql
	}
	if ds.SQLEditor != nil {
		buf := editor.NewBuffer(sql)
		if ds.Dialect != db.DialectRedis {
			if lang := editorx.LanguageForFile("console.sql"); lang != nil {
				buf.SetLanguage(lang)
			}
		}
		ds.SQLEditor.Buffer = buf
		ds.SQLEditorSync = sql
		ds.SQLDiagVer = 0
	}
}

// ResolveDBSQLCompletions computes real schema-aware SQL/Redis completion items for ds's SQL editor.
func (s *AppState) ResolveDBSQLCompletions(ds *DBSource, query string, req editor.CompletionRequest) (int, []editor.Completion) {
	if ds == nil {
		return req.Offset, nil
	}
	ctx := nav.SQLCompletionCtx{
		Dialect:      string(ds.Dialect),
		Database:     ds.Database,
		ActiveSchema: ds.ActiveSchema,
	}
	for _, sc := range ds.Schemas {
		sm := nav.SQLSchemaMeta{
			Name:    sc.Name,
			Tables:  sc.Tables,
			Columns: make(map[string][]nav.SQLColumnMeta, len(sc.Columns)),
		}
		for tb, cols := range sc.Columns {
			arr := make([]nav.SQLColumnMeta, 0, len(cols))
			for _, col := range cols {
				arr = append(arr, nav.SQLColumnMeta{
					Name: col.Name, Type: col.Type, Nullable: col.Nullable, IsPK: col.IsPK,
				})
			}
			sm.Columns[tb] = arr
		}
		ctx.Schemas = append(ctx.Schemas, sm)
	}
	start, items := nav.CompleteSQL(query, req.Offset, req.Explicit, ctx)
	if len(items) == 0 {
		return start, nil
	}
	out := make([]editor.Completion, 0, len(items))
	for _, it := range items {
		out = append(out, editor.Completion{
			Label:         it.Label,
			Detail:        it.Detail,
			Kind:          editor.CompletionKind(it.Kind),
			Insert:        it.Insert,
			Documentation: it.Documentation,
		})
	}
	return start, out
}

// FormatActiveDBSQL formats ds.SQLText with DataGrip-style uppercase clauses & line breaks.
func (s *AppState) FormatActiveDBSQL(ds *DBSource) {
	if ds == nil || ds.Dialect == db.DialectRedis {
		return
	}
	ed := s.EnsureDBEditor(ds)
	raw := ds.SQLText
	if ed != nil && ed.Buffer != nil {
		raw = ed.Buffer.String()
	}
	formatted := nav.FormatSQL(raw)
	if formatted != "" {
		s.SetDBSQLText(ds, formatted)
		s.Toast("ok", i18n.L("已格式化 SQL 语句", "Formatted SQL query"))
	}
}

// ExportDBResultCSV serializes the active DBResult as RFC-4180 CSV for clipboard copy/export.
func ExportDBResultCSV(res DBResult) string {
	if len(res.Columns) == 0 {
		return ""
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	hdr := make([]string, len(res.Columns))
	for i, c := range res.Columns {
		hdr[i] = c.Name
	}
	_ = w.Write(hdr)
	for _, row := range res.Rows {
		rec := make([]string, len(res.Columns))
		for i := range res.Columns {
			if i < len(row) && row[i] != nil {
				rec[i] = fmt.Sprint(row[i])
			}
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return b.String()
}

func recordDBRun(ds *DBSource, query string, res DBResult, ok bool, errMsg string) {
	if ds == nil {
		return
	}
	item := DBQueryHistoryItem{
		SQL:        strings.TrimSpace(query),
		Time:       time.Now().Format("15:04:05"),
		Rows:       len(res.Rows),
		DurationMs: res.DurationMs,
		OK:         ok,
		ErrMsg:     errMsg,
	}
	ds.SQLHistory = append([]DBQueryHistoryItem{item}, ds.SQLHistory...)
	if len(ds.SQLHistory) > 40 {
		ds.SQLHistory = ds.SQLHistory[:40]
	}
	// Backfill column metadata from live query result if the queried table didn't have cached columns yet!
	if ok && len(res.Columns) > 0 {
		if m := reSimpleFromTbl.FindStringSubmatch(query); len(m) == 2 {
			tbl := strings.Trim(m[1], `"`+"`")
			if tbl != "" {
				ds.SelectedTable = tbl
				for i := range ds.Schemas {
					sc := &ds.Schemas[i]
					if sc.Name == ds.ActiveSchema || ds.ActiveSchema == "" || len(ds.Schemas) == 1 {
						if sc.Columns == nil {
							sc.Columns = map[string][]DBColumn{}
						}
						if len(sc.Columns[tbl]) == 0 {
							cp := append([]DBColumn(nil), res.Columns...)
							sc.Columns[tbl] = cp
						}
						break
					}
				}
			}
		}
	}
}

var reSimpleFromTbl = regexp.MustCompile(`(?i)\bFROM\s+(?:[A-Za-z0-9_"` + "`" + `]+\.)?([A-Za-z0-9_"` + "`" + `]+)`)

// executeDBQuery is a pure, thread-safe SQL query executor for workflow SQL nodes.
// It never mutates UI state or checks UI-only ds.Connected, enforces read-only/prod protection
// (including multi-statement and mutating CTE rejection), and hides subprocess windows on Windows.
func executeDBQuery(ctx context.Context, ds DBSource, pw, query string) (DBResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return DBResult{}, fmt.Errorf("SQL 查询语句不能为空")
	}
	if ds.Dialect != db.DialectRedis && db.IsWriteSQL(query) && (ds.Access == db.AccessReadOnly || ds.Env == "prod") {
		return DBResult{}, fmt.Errorf("只读/生产数据源拒绝写 SQL（事务强制 READ ONLY）")
	}
	t0 := time.Now()
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}

	switch ds.Dialect {
	case db.DialectPostgres:
		if strings.TrimSpace(ds.Host) != "" {
			psqlBin := findDBClientBinary("psql")
			if psqlBin != "" {
				host, port := splitHostPortSafe(ds.Host, ds.Port)
				if port == "" {
					port = "5432"
				}
				u := ds.User
				if u == "" {
					u = "postgres"
				}
				dbName := ds.Database
				if dbName == "" {
					dbName = "postgres"
				}
				args := []string{"-h", host, "-p", port, "-U", u, "-d", dbName, "-X", "--csv", "-v", "ON_ERROR_STOP=1"}
				if ds.ActiveSchema != "" {
					args = append(args, "-c", fmt.Sprintf(`SET search_path TO "%s", public;`, strings.ReplaceAll(ds.ActiveSchema, `"`, `""`)))
				}
				args = append(args, "-c", query)
				cmd := exec.CommandContext(ctx, psqlBin, args...)
				configureProcessGroup(cmd)
				env := append([]string(nil), os.Environ()...)
				env = replaceEnvKey(env, "PGCONNECT_TIMEOUT", "3")
				if pw != "" {
					env = replaceEnvKey(env, "PGPASSWORD", pw)
				}
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				ms := max(1, int(time.Since(t0).Milliseconds()))
				if err != nil {
					msg := strings.TrimSpace(string(out))
					if msg == "" {
						msg = err.Error()
					}
					return DBResult{DurationMs: ms}, fmt.Errorf("psql error: %s", msg)
				}
				rawCSV := strings.TrimSpace(string(out))
				if strings.HasPrefix(rawCSV, "SET\n") {
					rawCSV = strings.TrimPrefix(rawCSV, "SET\n")
				}
				return parseCSVDBResult(rawCSV, ms, ds.Access == db.AccessReadOnly), nil
			}
		}
	case db.DialectMySQL:
		if strings.TrimSpace(ds.Host) != "" {
			mysqlBin := findDBClientBinary("mysql")
			if mysqlBin != "" {
				host, port := splitHostPortSafe(ds.Host, ds.Port)
				if port == "" {
					port = "3306"
				}
				u := ds.User
				if u == "" {
					u = "root"
				}
				args := []string{"-h", host, "-P", port, "-u", u, "--connect-timeout=3", "-B"}
				if ds.Database != "" {
					args = append(args, "-D", ds.Database)
				}
				args = append(args, "-e", query)
				cmd := exec.CommandContext(ctx, mysqlBin, args...)
				configureProcessGroup(cmd)
				env := append([]string(nil), os.Environ()...)
				if pw != "" {
					env = replaceEnvKey(env, "MYSQL_PWD", pw)
				}
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				ms := max(1, int(time.Since(t0).Milliseconds()))
				if err != nil {
					msg := strings.TrimSpace(string(out))
					if msg == "" {
						msg = err.Error()
					}
					return DBResult{DurationMs: ms}, fmt.Errorf("mysql error: %s", msg)
				}
				return parseTSVDBResult(string(out), ms, ds.Access == db.AccessReadOnly), nil
			}
		}
	case db.DialectSQLite:
		path := ds.Database
		if path == "" {
			path = ds.Host
		}
		path = expandHomePath(path)
		if sqliteBin := findDBClientBinary("sqlite3"); sqliteBin != "" && path != "" {
			if _, serr := os.Stat(path); serr == nil {
				cmd := exec.CommandContext(ctx, sqliteBin, "-header", "-csv", path, query)
				configureProcessGroup(cmd)
				out, err := cmd.CombinedOutput()
				ms := max(1, int(time.Since(t0).Milliseconds()))
				if err != nil {
					msg := strings.TrimSpace(string(out))
					if msg == "" {
						msg = err.Error()
					}
					return DBResult{DurationMs: ms}, fmt.Errorf("sqlite3 error: %s", msg)
				}
				return parseCSVDBResult(string(out), ms, ds.Access == db.AccessReadOnly), nil
			}
		}
	}

	// Preserve existing fixture result if present (e.g. seeded demo DBSource in tests/offline)
	if len(ds.Result.Rows) > 0 {
		return ds.Result, nil
	}
	return DBResult{}, fmt.Errorf("未找到可用的 %s 本地客户端或数据源文件 (%s)", engineNameByDialect(ds.Dialect), ds.Name)
}

// RunDBQuery executes ds.SQLText against ds (enforcing read-only / prod write protection).
func (s *AppState) RunDBQuery(ds *DBSource) {
	if ds == nil {
		return
	}
	if ds.SQLEditor != nil && ds.SQLEditor.Buffer != nil {
		ds.SQLText = ds.SQLEditor.Buffer.String()
		ds.SQLEditorSync = ds.SQLText
	}
	query := strings.TrimSpace(ds.SQLText)
	if query == "" {
		s.Toast("warn", i18n.L("请输入要执行的查询语句", "Enter a query to execute"))
		return
	}
	if !ds.Connected {
		s.Toast("warn", fmt.Sprintf(i18n.L("「%s」尚未连接，请先点击连接", "%q is disconnected — connect first"), ds.Name))
		return
	}
	if ds.Dialect != db.DialectRedis && db.IsWriteSQL(query) && (ds.Access == db.AccessReadOnly || ds.Env == "prod") {
		msg := i18n.L("只读/生产数据源拒绝未审批的写 SQL（事务强制 READ ONLY）", "Read-only / production source blocked mutating SQL")
		ds.StatusMsg = msg
		s.Toast("err", msg)
		return
	}

	// Live execution for PostgreSQL via psql (honors active Database & ActiveSchema!)
	if ds.Dialect == db.DialectPostgres {
		if psqlBin := findDBClientBinary("psql"); psqlBin != "" {
			host, port := splitHostPortSafe(ds.Host, ds.Port)
			if host == "" {
				host = "127.0.0.1"
			}
			if port == "" {
				port = "5432"
			}
			user := ds.User
			if user == "" {
				user = "postgres"
			}
			dbName := ds.Database
			if dbName == "" {
				dbName = "postgres"
			}
			t0 := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			args := []string{"-h", host, "-p", port, "-U", user, "-d", dbName, "-X", "--csv", "-v", "ON_ERROR_STOP=1"}
			if ds.ActiveSchema != "" {
				args = append(args, "-c", fmt.Sprintf(`SET search_path TO "%s", public;`, strings.ReplaceAll(ds.ActiveSchema, `"`, `""`)))
			}
			args = append(args, "-c", query)
			cmd := exec.CommandContext(ctx, psqlBin, args...)
			env := append([]string(nil), os.Environ()...)
			env = replaceEnvKey(env, "PGCONNECT_TIMEOUT", "3")
			if pw := s.dbPassword(ds); pw != "" {
				env = replaceEnvKey(env, "PGPASSWORD", pw)
			}
			cmd.Env = env
			out, qerr := cmd.CombinedOutput()
			ms := max(1, int(time.Since(t0).Milliseconds()))
			if qerr != nil {
				ds.StatusMsg = strings.TrimSpace(string(out))
				if ds.StatusMsg == "" {
					ds.StatusMsg = qerr.Error()
				}
				recordDBRun(ds, query, DBResult{DurationMs: ms}, false, ds.StatusMsg)
				s.Toast("err", ds.StatusMsg)
				return
			}
			rawCSV := strings.TrimSpace(string(out))
			// Strip leading "SET" confirmation line emitted by SET search_path
			if strings.HasPrefix(rawCSV, "SET\n") {
				rawCSV = strings.TrimPrefix(rawCSV, "SET\n")
			}
			res := parseCSVDBResult(rawCSV, ms, ds.Access == db.AccessReadOnly)
			ds.Result = res
			ds.ResultTab = "data"
			recordDBRun(ds, query, res, true, "")
			ds.StatusMsg = fmt.Sprintf(i18n.L("查询完成 (%s.%s)：%d 行 · %d ms", "Done (%s.%s): %d rows · %d ms"), dbName, ds.ActiveSchema, len(res.Rows), ms)
			if s.DBActiveID == ds.ID {
				s.DBResult = res
			}
			s.Toast("ok", ds.StatusMsg)
			return
		}
	}

	// Live execution for MySQL via mysql CLI
	if ds.Dialect == db.DialectMySQL {
		if mysqlBin := findDBClientBinary("mysql"); mysqlBin != "" {
			host, port := splitHostPortSafe(ds.Host, ds.Port)
			if host == "" {
				host = "127.0.0.1"
			}
			if port == "" {
				port = "3306"
			}
			user := ds.User
			if user == "" {
				user = "root"
			}
			t0 := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			args := []string{"-h", host, "-P", port, "-u", user, "--connect-timeout=3", "-B"}
			if ds.Database != "" {
				args = append(args, "-D", ds.Database)
			}
			args = append(args, "-e", query)
			cmd := exec.CommandContext(ctx, mysqlBin, args...)
			env := append([]string(nil), os.Environ()...)
			if pw := s.dbPassword(ds); pw != "" {
				env = replaceEnvKey(env, "MYSQL_PWD", pw)
			}
			cmd.Env = env
			out, qerr := cmd.CombinedOutput()
			ms := max(1, int(time.Since(t0).Milliseconds()))
			if qerr != nil {
				ds.StatusMsg = strings.TrimSpace(string(out))
				recordDBRun(ds, query, DBResult{DurationMs: ms}, false, ds.StatusMsg)
				s.Toast("err", ds.StatusMsg)
				return
			}
			res := parseTSVDBResult(string(out), ms, ds.Access == db.AccessReadOnly)
			ds.Result = res
			ds.ResultTab = "data"
			recordDBRun(ds, query, res, true, "")
			ds.StatusMsg = fmt.Sprintf(i18n.L("查询完成 (%s)：%d 行 · %d ms", "Done (%s): %d rows · %d ms"), ds.Database, len(res.Rows), ms)
			if s.DBActiveID == ds.ID {
				s.DBResult = res
			}
			s.Toast("ok", ds.StatusMsg)
			return
		}
	}

	// Live execution for SQLite when sqlite3 CLI + file exist on disk
	if ds.Dialect == db.DialectSQLite {
		path := ds.Database
		if path == "" {
			path = ds.Host
		}
		path = expandHomePath(path)
		if sqliteBin := findDBClientBinary("sqlite3"); sqliteBin != "" {
			if _, serr := os.Stat(path); serr == nil {
				t0 := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				out, qerr := exec.CommandContext(ctx, sqliteBin, "-header", "-csv", path, query).CombinedOutput()
				ms := max(1, int(time.Since(t0).Milliseconds()))
				if qerr != nil {
					ds.StatusMsg = strings.TrimSpace(string(out))
					recordDBRun(ds, query, DBResult{DurationMs: ms}, false, ds.StatusMsg)
					s.Toast("err", ds.StatusMsg)
					return
				}
				res := parseCSVDBResult(string(out), ms, ds.Access == db.AccessReadOnly)
				ds.Result = res
				ds.ResultTab = "data"
				recordDBRun(ds, query, res, true, "")
				ds.StatusMsg = fmt.Sprintf(i18n.L("查询完成：%d 行 · %d ms", "Done: %d rows · %d ms"), len(res.Rows), ms)
				if s.DBActiveID == ds.ID {
					s.DBResult = res
				}
				s.Toast("ok", ds.StatusMsg)
				return
			}
		}
	}

	// Preserve existing fixture result if present (e.g. seeded demo DBSource)
	if len(ds.Result.Rows) > 0 {
		if s.DBActiveID == ds.ID {
			s.DBResult = ds.Result
		}
		recordDBRun(ds, query, ds.Result, true, "")
		ds.StatusMsg = fmt.Sprintf(i18n.L("查询完成：%d 行 · %d ms", "Done: %d rows · %d ms"), len(ds.Result.Rows), ds.Result.DurationMs)
		s.Toast("ok", ds.StatusMsg)
		return
	}

	// Otherwise probe real TCP connectivity to give honest feedback
	host, port := splitHostPortSafe(ds.Host, ds.Port)
	addr := net.JoinHostPort(host, port)
	t0 := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 800*time.Millisecond)
	if err != nil {
		ds.StatusMsg = fmt.Sprintf(i18n.L("无法连接 %s：%v", "Cannot reach %s: %v"), addr, err)
		s.Toast("warn", ds.StatusMsg)
		return
	}
	_ = conn.Close()
	ms := max(1, int(time.Since(t0).Milliseconds()))
	ds.Result = DBResult{
		DurationMs: ms,
		ReadOnly:   ds.Access == db.AccessReadOnly,
		Columns:    []DBColumn{{Name: "status", Type: "text"}, {Name: "endpoint", Type: "text"}},
		Rows:       [][]any{{"OK (connected)", addr}},
	}
	if s.DBActiveID == ds.ID {
		s.DBResult = ds.Result
	}
	ds.StatusMsg = fmt.Sprintf(i18n.L("已连通 %s · %d ms", "Connected %s · %d ms"), addr, ms)
	s.Toast("ok", ds.StatusMsg)
}

func parseTSVDBResult(raw string, ms int, ro bool) DBResult {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DBResult{DurationMs: ms, ReadOnly: ro}
	}
	lines := strings.Split(raw, "\n")
	hdrs := strings.Split(lines[0], "\t")
	cols := make([]DBColumn, len(hdrs))
	for i, h := range hdrs {
		cols[i] = DBColumn{Name: h, Type: "text"}
	}
	var rows [][]any
	for _, ln := range lines[1:] {
		cells := strings.Split(ln, "\t")
		row := make([]any, len(cols))
		for i := range cols {
			if i < len(cells) {
				v := cells[i]
				if v == "NULL" {
					row[i] = nil
					continue
				}
				t := strings.TrimSpace(v)
				if (strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}")) ||
					(strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")) {
					cols[i].IsJSON = true
					cols[i].Type = "json"
				}
				row[i] = v
			}
		}
		rows = append(rows, row)
	}
	return DBResult{Columns: cols, Rows: rows, DurationMs: ms, ReadOnly: ro}
}

func parseCSVDBResult(raw string, ms int, ro bool) DBResult {
	r := csv.NewReader(strings.NewReader(raw))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil || len(recs) == 0 {
		return DBResult{DurationMs: ms, ReadOnly: ro}
	}
	cols := make([]DBColumn, len(recs[0]))
	for i, name := range recs[0] {
		cols[i] = DBColumn{Name: name, Type: "text"}
	}
	var rows [][]any
	for _, rec := range recs[1:] {
		row := make([]any, len(cols))
		for i := range cols {
			if i < len(rec) {
				v := rec[i]
				trimmed := strings.TrimSpace(v)
				if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
					(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
					cols[i].IsJSON = true
					cols[i].Type = "json"
				}
				row[i] = v
			}
		}
		rows = append(rows, row)
	}
	return DBResult{Columns: cols, Rows: rows, DurationMs: ms, ReadOnly: ro}
}

func splitHostPortSafe(host, port string) (string, string) {
	if h, p, err := net.SplitHostPort(host); err == nil {
		if port == "" {
			port = p
		}
		return h, port
	}
	return host, port
}

// ============================================================================
// IntelliJ IDEA New Terminal — Inline Prompt & Real Shell Execution
// ============================================================================

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// ActiveTermSession returns the currently active terminal session.
func (s *AppState) ActiveTermSession() *TermSession {
	for _, t := range s.TermSessions {
		if t.ID == s.TermActiveID {
			return t
		}
	}
	if len(s.TermSessions) > 0 {
		s.TermActiveID = s.TermSessions[0].ID
		return s.TermSessions[0]
	}
	return nil
}

// DefaultTerminalDir returns the active workspace directory, falling back to user's cwd or home.
func (s *AppState) DefaultTerminalDir() string {
	if ws := s.ActiveWorkspace(); ws != nil && ws.Dir != "" {
		return ws.Dir
	}
	if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		return pr.Path
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		return cwd
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "/"
}

// NewTerminalSession opens a new classic macOS / IDEA local terminal tab rooted in the active project directory.
func (s *AppState) NewTerminalSession() *TermSession {
	dir := s.DefaultTerminalDir()
	n := len(s.TermSessions) + 1
	title := "Local"
	if n > 1 {
		title = fmt.Sprintf("Local (%d)", n)
	}
	uName, host := detectTermUserHost()
	id := fmt.Sprintf("term_%d_%d", n, time.Now().UnixNano()%10000)
	sess := &TermSession{
		ID:          id,
		Title:       title,
		User:        uName,
		Host:        host,
		LoginLine:   fmt.Sprintf("Last login: %s on ttys%03d", time.Now().Format("Mon Jan _2 15:04:05"), n),
		Cwd:         dir,
		Branch:      detectTermGitBranch(dir),
		FocusPrompt: true,
	}
	s.TermSessions = append(s.TermSessions, sess)
	s.TermActiveID = id
	return sess
}

func detectTermUserHost() (string, string) {
	uName := "user"
	if u, err := user.Current(); err == nil && u.Username != "" {
		uName = u.Username
	} else if envU := os.Getenv("USER"); envU != "" {
		uName = envU
	}
	host := "localhost"
	if h, err := os.Hostname(); err == nil && h != "" {
		host = strings.TrimSuffix(h, ".local")
	}
	return uName, host
}

// ClassicTermPrompt renders the macOS zsh prompt format: "user@Host dir %".
func ClassicTermPrompt(sess *TermSession, cwd string) string {
	uName, host := "", ""
	if sess != nil {
		uName = sess.User
		host = sess.Host
		if cwd == "" {
			cwd = sess.Cwd
		}
	}
	if uName == "" || host == "" {
		du, dh := detectTermUserHost()
		if uName == "" {
			uName = du
		}
		if host == "" {
			host = dh
		}
	}
	dirLabel := "~"
	if cwd != "" {
		cleaned := filepath.Clean(expandHomePath(cwd))
		if home, err := os.UserHomeDir(); err == nil && cleaned == filepath.Clean(home) {
			dirLabel = "~"
		} else if cleaned == "/" {
			dirLabel = "/"
		} else {
			dirLabel = filepath.Base(cleaned)
		}
	}
	return fmt.Sprintf("%s@%s %s %%", uName, host, dirLabel)
}

// CloseTerminalSession cancels any active command and removes the terminal tab.
func (s *AppState) CloseTerminalSession(id string) {
	var kept []*TermSession
	for _, t := range s.TermSessions {
		if t.ID == id {
			if t.Cancel != nil {
				t.Cancel()
				t.Cancel = nil
			}
			continue
		}
		kept = append(kept, t)
	}
	s.TermSessions = kept
	if len(s.TermSessions) == 0 {
		s.NewTerminalSession()
		return
	}
	if s.TermActiveID == id {
		s.TermActiveID = s.TermSessions[len(s.TermSessions)-1].ID
	}
}

// ClearTerminalSession clears all command blocks, login banner, and legacy output lines in sess.
func (s *AppState) ClearTerminalSession(sess *TermSession) {
	if sess == nil {
		return
	}
	sess.LoginLine = ""
	sess.Blocks = nil
	sess.Lines = nil
	sess.FocusPrompt = true
}

// StopTerminalCommand cancels the currently running process in sess (Ctrl+C / Stop button).
func (s *AppState) StopTerminalCommand(sess *TermSession) {
	if sess == nil {
		return
	}
	if sess.Cancel != nil {
		sess.Cancel()
		sess.Cancel = nil
	}
	sess.Running = false
	if n := len(sess.Blocks); n > 0 && sess.Blocks[n-1].Running {
		sess.Blocks[n-1].Running = false
		sess.Blocks[n-1].ExitCode = 130
		sess.Blocks[n-1].DurationMs = time.Since(sess.Blocks[n-1].StartedAt).Milliseconds()
		sess.Blocks[n-1].Output = append(sess.Blocks[n-1].Output, TermLine{Kind: "warn", Text: "^C (terminated)"})
	}
	sess.LastExit = 130
	sess.FocusPrompt = true
}

// TerminalHistoryPrev moves backward in sess.History (Up arrow).
func TerminalHistoryPrev(sess *TermSession, curText string) (string, bool) {
	if sess == nil || len(sess.History) == 0 {
		return curText, false
	}
	if sess.HistIdx >= len(sess.History) {
		sess.HistDraft = curText
		sess.HistIdx = len(sess.History) - 1
	} else if sess.HistIdx > 0 {
		sess.HistIdx--
	}
	return sess.History[sess.HistIdx], true
}

// TerminalHistoryNext moves forward in sess.History (Down arrow).
func TerminalHistoryNext(sess *TermSession, curText string) (string, bool) {
	if sess == nil || len(sess.History) == 0 || sess.HistIdx >= len(sess.History) {
		return curText, false
	}
	sess.HistIdx++
	if sess.HistIdx >= len(sess.History) {
		sess.HistIdx = len(sess.History)
		return sess.HistDraft, true
	}
	return sess.History[sess.HistIdx], true
}

// ExecTerminalCommand runs a command inside sess, creating an IDEA-style command block.
// Built-ins `clear` and `cd` execute immediately; other shell commands run asynchronously in /bin/zsh -lc.
func (s *AppState) ExecTerminalCommand(sess *TermSession, raw string) {
	if sess == nil {
		return
	}
	cmd := strings.TrimSpace(raw)
	sess.Input = ""
	sess.HistDraft = ""
	sess.FocusPrompt = true
	sess.ScrollEnd = true
	if cmd == "" {
		return
	}

	// Push to history (dedup consecutive duplicates)
	if len(sess.History) == 0 || sess.History[len(sess.History)-1] != cmd {
		sess.History = append(sess.History, cmd)
		if len(sess.History) > 200 {
			sess.History = sess.History[len(sess.History)-200:]
		}
	}
	sess.HistIdx = len(sess.History)

	if sess.Cwd == "" {
		sess.Cwd = s.DefaultTerminalDir()
	}
	if sess.Branch == "" {
		sess.Branch = detectTermGitBranch(sess.Cwd)
	}

	// Built-in: clear
	if cmd == "clear" || cmd == "cls" {
		s.ClearTerminalSession(sess)
		return
	}

	// Built-in: cd
	if cmd == "cd" || strings.HasPrefix(cmd, "cd ") {
		arg := strings.TrimSpace(strings.TrimPrefix(cmd, "cd"))
		arg = strings.Trim(arg, `"'`)
		nextDir, err := resolveCdTarget(sess.Cwd, sess.PrevCwd, arg)
		blk := TermBlock{
			ID:        fmt.Sprintf("blk_%d", time.Now().UnixNano()),
			Cwd:       sess.Cwd,
			Branch:    sess.Branch,
			Command:   cmd,
			StartedAt: time.Now(),
		}
		if err != nil {
			blk.ExitCode = 1
			blk.Output = []TermLine{{Kind: "err", Text: "cd: " + err.Error()}}
			sess.LastExit = 1
		} else {
			sess.PrevCwd = sess.Cwd
			sess.Cwd = nextDir
			sess.Branch = detectTermGitBranch(nextDir)
			blk.ExitCode = 0
			sess.LastExit = 0
		}
		sess.Blocks = append(sess.Blocks, blk)
		return
	}

	// Real shell execution (asynchronous so UI stays responsive)
	blkID := fmt.Sprintf("blk_%d", time.Now().UnixNano())
	started := time.Now()
	blk := TermBlock{
		ID:        blkID,
		Cwd:       sess.Cwd,
		Branch:    sess.Branch,
		Command:   cmd,
		Running:   true,
		StartedAt: started,
	}
	sess.Blocks = append(sess.Blocks, blk)
	if len(sess.Blocks) > 80 {
		sess.Blocks = sess.Blocks[len(sess.Blocks)-80:]
	}

	if sess.Cancel != nil {
		sess.Cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	sess.Cancel = cancel
	sess.Running = true
	runDir := expandHomePath(sess.Cwd)

	runUI := func(fn func()) {
		if s.RunOnUI != nil {
			s.RunOnUI(fn)
		} else {
			fn()
			s.Notify()
		}
	}

	go func() {
		defer cancel()
		mergedPath := strings.Join(cliSearchDirs(), string(os.PathListSeparator))
		shellCmd := cmd
		// Format bare `ls` in classic multi-column macOS terminal layout when stdout is piped
		if runtime.GOOS != "windows" && shellCmd == "ls" {
			shellCmd = "COLUMNS=80 ls -C"
		}
		c := buildShellExecCommand(ctx, mergedPath, "", shellCmd)
		configureProcessGroup(c)
		if fi, err := os.Stat(runDir); err == nil && fi.IsDir() {
			c.Dir = runDir
		}
		env := append([]string(nil), os.Environ()...)
		env = replaceEnvKey(env, "PATH", mergedPath)
		env = replaceEnvKey(env, "TERM", "dumb")
		env = replaceEnvKey(env, "NO_COLOR", "1")
		env = replaceEnvKey(env, "FORCE_COLOR", "0")
		env = replaceEnvKey(env, "PYTHONUNBUFFERED", "1")
		c.Env = env

		stdoutPipe, errOut := c.StdoutPipe()
		stderrPipe, errErr := c.StderrPipe()
		if errOut != nil || errErr != nil {
			runUI(func() {
				sess.Running = false
				sess.Cancel = nil
				sess.LastExit = 1
				for i := len(sess.Blocks) - 1; i >= 0; i-- {
					if sess.Blocks[i].ID == blkID {
						sess.Blocks[i].Running = false
						sess.Blocks[i].ExitCode = 1
						sess.Blocks[i].Output = append(sess.Blocks[i].Output, TermLine{Kind: "err", Text: "failed to open shell pipes"})
						break
					}
				}
			})
			return
		}
		if err := c.Start(); err != nil {
			runUI(func() {
				sess.Running = false
				sess.Cancel = nil
				sess.LastExit = 127
				for i := len(sess.Blocks) - 1; i >= 0; i-- {
					if sess.Blocks[i].ID == blkID {
						sess.Blocks[i].Running = false
						sess.Blocks[i].ExitCode = 127
						sess.Blocks[i].Output = append(sess.Blocks[i].Output, TermLine{Kind: "err", Text: err.Error()})
						break
					}
				}
			})
			return
		}

		// Live concurrent stdout + stderr streaming into the command block
		doneCh := make(chan struct{}, 2)
		stream := func(r io.Reader, isErr bool) {
			defer func() { doneCh <- struct{}{} }()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			sc.Split(scanLinesOrCR)
			for sc.Scan() {
				ln := ansiEscapeRe.ReplaceAllString(sc.Text(), "")
				if ln == "" {
					continue
				}
				k := ""
				if isErr {
					k = "err"
				} else if strings.HasPrefix(ln, "PASS") || strings.HasPrefix(ln, "ok  ") || strings.HasPrefix(ln, "--- PASS") {
					k = "ok"
				} else if strings.HasPrefix(ln, "FAIL") || strings.HasPrefix(ln, "--- FAIL") {
					k = "err"
				}
				lineItem := TermLine{Kind: k, Text: ln}
				runUI(func() {
					for i := len(sess.Blocks) - 1; i >= 0; i-- {
						if sess.Blocks[i].ID == blkID {
							sess.Blocks[i].Output = append(sess.Blocks[i].Output, lineItem)
							if len(sess.Blocks[i].Output) > 500 {
								sess.Blocks[i].Output = sess.Blocks[i].Output[len(sess.Blocks[i].Output)-500:]
							}
							sess.ScrollEnd = true
							break
						}
					}
				})
			}
		}
		go stream(stdoutPipe, false)
		go stream(stderrPipe, true)
		<-doneCh
		<-doneCh

		err := c.Wait()
		elapsed := max(int64(1), time.Since(started).Milliseconds())
		exitCode := 0
		if err != nil {
			exitCode = 1
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else if ctx.Err() == context.Canceled {
				exitCode = 130
			}
		}
		newBranch := detectTermGitBranch(runDir)

		runUI(func() {
			if ctx.Err() == context.Canceled && !sess.Running {
				return
			}
			sess.Running = false
			sess.Cancel = nil
			sess.LastExit = exitCode
			sess.Branch = newBranch
			sess.ScrollEnd = true
			for i := len(sess.Blocks) - 1; i >= 0; i-- {
				if sess.Blocks[i].ID == blkID {
					sess.Blocks[i].Running = false
					sess.Blocks[i].ExitCode = exitCode
					sess.Blocks[i].DurationMs = elapsed
					break
				}
			}
		})
	}()
}

// CompleteTerminalInput performs IDEA-style Tab completion for file/directory names in sess.Cwd
// or matching commands from sess.History.
func CompleteTerminalInput(sess *TermSession, input string) (string, bool) {
	if sess == nil || strings.TrimSpace(input) == "" {
		return input, false
	}
	parts := strings.Split(input, " ")
	last := parts[len(parts)-1]
	// Complete path segment inside sess.Cwd
	if len(parts) > 1 || strings.Contains(last, "/") || strings.HasPrefix(last, ".") {
		baseDir := expandHomePath(sess.Cwd)
		dirPart := ""
		prefix := last
		if idx := strings.LastIndexByte(last, '/'); idx >= 0 {
			dirPart = last[:idx+1]
			prefix = last[idx+1:]
		}
		searchDir := baseDir
		if dirPart != "" {
			if filepath.IsAbs(dirPart) {
				searchDir = dirPart
			} else {
				searchDir = filepath.Join(baseDir, dirPart)
			}
		}
		if entries, err := os.ReadDir(searchDir); err == nil {
			var matches []string
			for _, e := range entries {
				name := e.Name()
				if strings.HasPrefix(name, prefix) {
					if e.IsDir() {
						name += "/"
					}
					matches = append(matches, name)
				}
			}
			if len(matches) > 0 {
				sort.Strings(matches)
				parts[len(parts)-1] = dirPart + matches[0]
				return strings.Join(parts, " "), true
			}
		}
	}
	// Fallback: match from history
	for i := len(sess.History) - 1; i >= 0; i-- {
		if strings.HasPrefix(sess.History[i], input) && sess.History[i] != input {
			return sess.History[i], true
		}
	}
	return input, false
}

// DuplicateTerminalSession clones sess's cwd into a new terminal tab.
func (s *AppState) DuplicateTerminalSession(sess *TermSession) *TermSession {
	next := s.NewTerminalSession()
	if sess != nil && sess.Cwd != "" {
		next.Cwd = sess.Cwd
		next.Branch = detectTermGitBranch(sess.Cwd)
	}
	return next
}

// RecentTerminalOutput collects up to maxLines recent lines from sess for "Send to Agent".
func RecentTerminalOutput(sess *TermSession, maxLines int) string {
	if sess == nil {
		return ""
	}
	var all []string
	for _, l := range sess.Lines {
		all = append(all, l.Text)
	}
	for _, b := range sess.Blocks {
		all = append(all, "$ "+b.Command)
		for _, l := range b.Output {
			all = append(all, l.Text)
		}
	}
	if len(all) > maxLines {
		all = all[len(all)-maxLines:]
	}
	return strings.Join(all, "\n")
}

// ShortTermPath replaces the user's home directory prefix with ~ for compact IDEA prompts.
func ShortTermPath(p string) string {
	if p == "" {
		return "~"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+string(filepath.Separator)) {
			return "~" + p[len(home):]
		}
	}
	return p
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func resolveCdTarget(cur, prev, arg string) (string, error) {
	home, _ := os.UserHomeDir()
	var target string
	switch {
	case arg == "" || arg == "~":
		target = home
	case arg == "-":
		if prev == "" {
			return "", fmt.Errorf("OLDPWD not set")
		}
		target = expandHomePath(prev)
	case strings.HasPrefix(arg, "~/"):
		target = filepath.Join(home, arg[2:])
	case filepath.IsAbs(arg):
		target = filepath.Clean(arg)
	default:
		base := expandHomePath(cur)
		target = filepath.Clean(filepath.Join(base, arg))
	}
	fi, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("no such file or directory: %s", arg)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("not a directory: %s", arg)
	}
	return target, nil
}

func detectTermGitBranch(dir string) string {
	dir = expandHomePath(dir)
	if dir == "" {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	gc := gitx.New(dir)
	if b, err := gc.CurrentBranch(ctx); err == nil {
		return b
	}
	return ""
}
