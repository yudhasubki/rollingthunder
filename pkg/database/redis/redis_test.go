package redis

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"rollingthunder/pkg/database"
)

// miniRESPServer is a lightweight in-process RESP2 server for testing the Redis driver over real TCP.
type miniRESPServer struct {
	listener net.Listener
	mu       sync.Mutex
	strings  map[string]string
	hashes   map[string]map[string]string
	ttls     map[string]int64
}

func startMiniRESPServer(t *testing.T) (*miniRESPServer, string, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &miniRESPServer{
		listener: ln,
		strings: map[string]string{
			"user:1":    `{"name":"alice"}`,
			"user:2":    `{"name":"bob"}`,
			"cache:top": "ready",
		},
		hashes: map[string]map[string]string{
			"session:42": {"user": "alice", "role": "admin"},
		},
		ttls: map[string]int64{
			"user:1":     -1,
			"user:2":     300,
			"cache:top":  60,
			"session:42": 120,
		},
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.handleConn(conn)
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()
	})

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return srv, host, port
}

func (s *miniRESPServer) handleConn(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		args, err := readRESPCommand(reader)
		if err != nil {
			return
		}
		if len(args) == 0 {
			continue
		}
		resp := s.execute(args)
		if _, err := conn.Write([]byte(resp)); err != nil {
			return
		}
	}
}

func readRESPCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return strings.Fields(line), nil
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		lenLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		lenLine = strings.TrimRight(lenLine, "\r\n")
		n, err := strconv.Atoi(strings.TrimPrefix(lenLine, "$"))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:n]))
	}
	return args, nil
}

func respBulk(s string) string {
	return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s)
}

func respArray(items []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(items))
	for _, item := range items {
		b.WriteString(respBulk(item))
	}
	return b.String()
}

func (s *miniRESPServer) allKeysLocked() []string {
	keys := make([]string, 0, len(s.strings)+len(s.hashes))
	for k := range s.strings {
		keys = append(keys, k)
	}
	for k := range s.hashes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *miniRESPServer) execute(args []string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	cmd := strings.ToUpper(args[0])
	switch cmd {
	case "HELLO":
		return "-ERR unknown command 'HELLO'\r\n"
	case "CLIENT":
		if len(args) >= 2 && strings.ToUpper(args[1]) == "LIST" {
			return respBulk("id=10 addr=127.0.0.1:51000 name=app db=0 age=120 idle=2 flags=N cmd=get\nid=11 addr=127.0.0.1:51001 name=worker db=0 age=450 idle=12 flags=b cmd=blpop\n")
		}
		return "+OK\r\n"
	case "SELECT":
		return "+OK\r\n"
	case "PING":
		return "+PONG\r\n"
	case "INFO":
		return respBulk("# Server\r\nredis_version:7.2.5\r\nuptime_in_seconds:86400\r\n# Clients\r\nconnected_clients:2\r\nblocked_clients:1\r\n# Memory\r\nused_memory:10485760\r\nused_memory_peak:15728640\r\nmaxmemory:1073741824\r\nmem_fragmentation_ratio:1.12\r\n# Stats\r\ninstantaneous_ops_per_sec:342\r\nkeyspace_hits:900\r\nkeyspace_misses:100\r\nevicted_keys:0\r\nexpired_keys:45\r\n# Replication\r\nrole:master\r\n# Keyspace\r\ndb0:keys=4,expires=3,avg_ttl=160000\r\n")
	case "MEMORY":
		return ":128\r\n"
	case "OBJECT":
		return respBulk("embstr")
	case "SLOWLOG":
		return "*0\r\n"
	case "PUBLISH":
		return ":1\r\n"
	case "CONFIG":
		if len(args) >= 3 && strings.ToUpper(args[1]) == "GET" && args[2] == "databases" {
			return respArray([]string{"databases", "16"})
		}
		return "*0\r\n"
	case "DBSIZE":
		return fmt.Sprintf(":%d\r\n", len(s.strings)+len(s.hashes))
	case "SCAN":
		pattern := "*"
		for i := 2; i+1 < len(args); i++ {
			if strings.ToUpper(args[i]) == "MATCH" {
				pattern = args[i+1]
			}
		}
		matched := make([]string, 0)
		for _, k := range s.allKeysLocked() {
			ok, _ := path.Match(pattern, k)
			if pattern == "*" || ok {
				matched = append(matched, k)
			}
		}
		return fmt.Sprintf("*2\r\n%s%s", respBulk("0"), respArray(matched))
	case "TYPE":
		key := args[1]
		if _, ok := s.strings[key]; ok {
			return "+string\r\n"
		}
		if _, ok := s.hashes[key]; ok {
			return "+hash\r\n"
		}
		return "+none\r\n"
	case "TTL":
		key := args[1]
		if ttl, ok := s.ttls[key]; ok {
			return fmt.Sprintf(":%d\r\n", ttl)
		}
		return ":-2\r\n"
	case "GET":
		if val, ok := s.strings[args[1]]; ok {
			return respBulk(val)
		}
		return "$-1\r\n"
	case "STRLEN":
		return fmt.Sprintf(":%d\r\n", len(s.strings[args[1]]))
	case "HGETALL":
		m := s.hashes[args[1]]
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]string, 0, len(keys)*2)
		for _, k := range keys {
			items = append(items, k, m[k])
		}
		return respArray(items)
	case "HLEN":
		return fmt.Sprintf(":%d\r\n", len(s.hashes[args[1]]))
	case "HSET":
		key := args[1]
		if s.hashes[key] == nil {
			s.hashes[key] = make(map[string]string)
			s.ttls[key] = -1
		}
		added := 0
		for i := 2; i+1 < len(args); i += 2 {
			if _, exists := s.hashes[key][args[i]]; !exists {
				added++
			}
			s.hashes[key][args[i]] = args[i+1]
		}
		return fmt.Sprintf(":%d\r\n", added)
	case "HDEL":
		key := args[1]
		removed := 0
		if m, ok := s.hashes[key]; ok {
			for _, f := range args[2:] {
				if _, exists := m[f]; exists {
					delete(m, f)
					removed++
				}
			}
			if len(m) == 0 {
				delete(s.hashes, key)
			}
		}
		return fmt.Sprintf(":%d\r\n", removed)
	case "RENAME":
		oldKey, newKey := args[1], args[2]
		if val, ok := s.strings[oldKey]; ok {
			s.strings[newKey] = val
			delete(s.strings, oldKey)
		}
		if m, ok := s.hashes[oldKey]; ok {
			s.hashes[newKey] = m
			delete(s.hashes, oldKey)
		}
		if ttl, ok := s.ttls[oldKey]; ok {
			s.ttls[newKey] = ttl
			delete(s.ttls, oldKey)
		}
		return "+OK\r\n"
	case "SET":
		key, val := args[1], args[2]
		delete(s.hashes, key)
		s.strings[key] = val
		s.ttls[key] = -1
		for i := 3; i+1 < len(args); i++ {
			if strings.ToUpper(args[i]) == "EX" {
				if sec, err := strconv.ParseInt(args[i+1], 10, 64); err == nil {
					s.ttls[key] = sec
				}
			}
		}
		return "+OK\r\n"
	case "EXPIRE":
		if sec, err := strconv.ParseInt(args[2], 10, 64); err == nil {
			s.ttls[args[1]] = sec
		}
		return ":1\r\n"
	case "PERSIST":
		s.ttls[args[1]] = -1
		return ":1\r\n"
	case "DEL":
		removed := 0
		for _, k := range args[1:] {
			if _, ok := s.strings[k]; ok {
				delete(s.strings, k)
				delete(s.ttls, k)
				removed++
			}
			if _, ok := s.hashes[k]; ok {
				delete(s.hashes, k)
				delete(s.ttls, k)
				removed++
			}
		}
		return fmt.Sprintf(":%d\r\n", removed)
	default:
		return "+OK\r\n"
	}
}

func TestRedisCapabilitiesAndCommandSafety(t *testing.T) {
	driver := NewRedis(context.Background(), Config{})
	caps := driver.Capabilities()
	if err := caps.Validate(); err != nil {
		t.Fatalf("Capabilities().Validate() error = %v", err)
	}
	if caps.Engine != database.DriverRedis || !caps.SSHConnections {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	commands := SplitCommands("# comment\nGET user:1\n\n-- sql style comment\nSET \"a:b\" \"hello world\" EX 60")
	if len(commands) != 2 {
		t.Fatalf("SplitCommands() = %v", commands)
	}
	if IsWriteCommand("GET user:1") {
		t.Fatalf("GET should be read-only")
	}
	if IsWriteCommand("CONFIG GET databases") {
		t.Fatalf("CONFIG GET should be read-only")
	}
	if !IsWriteCommand("SET user:1 value") {
		t.Fatalf("SET must be classified as write")
	}
	if !IsWriteCommand("FLUSHALL") {
		t.Fatalf("FLUSHALL must be classified as write")
	}
}

func TestRedisDriverEndToEnd(t *testing.T) {
	_, host, port := startMiniRESPServer(t)
	driver := NewRedis(context.Background(), Config{
		Host: host,
		Port: port,
		Db:   "0",
	})
	defer driver.Close()

	if err := driver.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}

	info, err := driver.GetDatabaseInfo()
	if err != nil || info.Engine != "Redis" || info.Version != "7.2.5" {
		t.Fatalf("GetDatabaseInfo() = %+v, %v", info, err)
	}

	schemas, err := driver.GetSchemas()
	if err != nil || len(schemas) != 16 || schemas[0] != "db0" {
		t.Fatalf("GetSchemas() = %v, %v", schemas, err)
	}

	collections, err := driver.GetCollections("db0")
	if err != nil {
		t.Fatalf("GetCollections() error = %v", err)
	}
	if len(collections) < 4 || collections[0] != "keys" {
		t.Fatalf("unexpected collections: %v", collections)
	}

	count, err := driver.CountCollectionData(database.Table{Schema: "db0", Name: "keys"})
	if err != nil || count != 4 {
		t.Fatalf("CountCollectionData() = %d, %v", count, err)
	}

	_, rows, err := driver.GetCollectionData(database.Table{Schema: "db0", Name: "user:*", Limit: 50})
	if err != nil || len(rows) != 2 {
		t.Fatalf("GetCollectionData(user:*) = %d rows, %v", len(rows), err)
	}

	// Insert, Update, Delete
	if err := driver.InsertRow(database.Table{Schema: "db0", Name: "keys"}, map[string]interface{}{
		"key":   "user:3",
		"type":  "string",
		"value": "charlie",
		"ttl":   "90",
	}); err != nil {
		t.Fatalf("InsertRow() error = %v", err)
	}

	if err := driver.UpdateRow(database.Table{Schema: "db0", Name: "keys"}, map[string]interface{}{
		"key":   "user:3",
		"value": "charlie-updated",
	}, "key"); err != nil {
		t.Fatalf("UpdateRow() error = %v", err)
	}

	res, err := driver.ExecuteQuery(context.Background(), "GET user:3", database.QueryOptions{})
	if err != nil || len(res.Rows) != 1 || res.Rows[0]["result"] != "charlie-updated" {
		t.Fatalf("ExecuteQuery(GET user:3) = %+v, %v", res, err)
	}

	infoRes, err := driver.ExecuteQuery(context.Background(), "INFO", database.QueryOptions{})
	if err != nil || len(infoRes.Columns) != 3 || len(infoRes.Rows) < 2 {
		t.Fatalf("ExecuteQuery(INFO) = %+v, %v", infoRes, err)
	}

	var buf bytes.Buffer
	stats, err := driver.ExportTable(context.Background(), database.TableExportRequest{
		Table: database.Table{Schema: "db0", Name: "user:*"},
		Options: database.ExportOptions{
			Format: database.ExportFormatJSON,
			JSON:   database.JSONOptions{Pretty: false},
		},
	}, &buf)
	if err != nil || stats.Rows != 3 {
		t.Fatalf("ExportTable() = %+v, %v", stats, err)
	}

	if err := driver.DeleteRow(database.Table{Schema: "db0", Name: "keys"}, "key", "user:3"); err != nil {
		t.Fatalf("DeleteRow() error = %v", err)
	}
}

func TestRedisPostConnectSurvivesCanceledAttemptContext(t *testing.T) {
	_, host, port := startMiniRESPServer(t)

	// Service.Connect cancels attempt.ctx as soon as Connect returns.
	attemptCtx, cancelAttempt := context.WithCancel(context.Background())
	driver := NewRedis(attemptCtx, Config{
		Host: host,
		Port: port,
		Db:   "0",
	})
	defer driver.Close()

	if err := driver.Connect(attemptCtx); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	cancelAttempt()

	if err := driver.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() after canceled connect context failed: %v", err)
	}
	info, err := driver.GetDatabaseInfo()
	if err != nil || info.Version != "7.2.5" {
		t.Fatalf("GetDatabaseInfo() after canceled connect context = %+v, %v", info, err)
	}
	schemas, err := driver.GetSchemas()
	if err != nil || len(schemas) != 16 {
		t.Fatalf("GetSchemas() after canceled connect context = %v, %v", schemas, err)
	}
	collections, err := driver.GetCollections("db0")
	if err != nil || len(collections) < 4 {
		t.Fatalf("GetCollections() after canceled connect context = %v, %v", collections, err)
	}
	count, err := driver.CountCollectionData(database.Table{Schema: "db0", Name: "keys"})
	if err != nil || count != 4 {
		t.Fatalf("CountCollectionData() after canceled connect context = %d, %v", count, err)
	}
	_, rows, err := driver.GetCollectionData(database.Table{Schema: "db0", Name: "keys", Limit: 10})
	if err != nil || len(rows) != 4 {
		t.Fatalf("GetCollectionData() after canceled connect context = %d rows, %v", len(rows), err)
	}
	objects, err := driver.ListObjects(context.Background(), database.ObjectFilter{Schema: "db0"})
	if err != nil || len(objects) < 4 || objects[0].DisplayName != "All keys" || objects[0].Description != "4 keys" {
		t.Fatalf("ListObjects() = %+v, %v", objects, err)
	}
}

func TestRedisUnderscorePrefixGrouping(t *testing.T) {
	buckets := groupKeyPrefixes([]string{
		"laravel_database_1",
		"laravel_database_2",
		"laravel_database_3",
		"single_key",
	})
	if len(buckets) != 1 || buckets[0].pattern != "laravel_database_*" || buckets[0].count != 3 {
		t.Fatalf("unexpected underscore prefix buckets: %+v", buckets)
	}
}
