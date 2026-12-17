package dynamodb

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rollingthunder/pkg/database"
)

func startMockDynamoDBServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		target := r.Header.Get("X-Amz-Target")
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		switch {
		case strings.HasSuffix(target, ".ListTables"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"TableNames": []string{"orders", "users"},
			})
		case strings.HasSuffix(target, ".DescribeTable"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Table": map[string]interface{}{
					"TableName":      "users",
					"TableStatus":    "ACTIVE",
					"ItemCount":      2,
					"TableSizeBytes": 512,
					"KeySchema": []map[string]string{
						{"AttributeName": "pk", "KeyType": "HASH"},
						{"AttributeName": "sk", "KeyType": "RANGE"},
					},
					"AttributeDefinitions": []map[string]string{
						{"AttributeName": "pk", "AttributeType": "S"},
						{"AttributeName": "sk", "AttributeType": "S"},
						{"AttributeName": "email", "AttributeType": "S"},
					},
					"GlobalSecondaryIndexes": []map[string]interface{}{
						{
							"IndexName": "email-index",
							"KeySchema": []map[string]string{
								{"AttributeName": "email", "KeyType": "HASH"},
							},
							"Projection": map[string]string{"ProjectionType": "ALL"},
						},
					},
				},
			})
		case strings.HasSuffix(target, ".Scan"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Items": []map[string]interface{}{
					{
						"pk":    map[string]string{"S": "USER#1"},
						"sk":    map[string]string{"S": "PROFILE"},
						"email": map[string]string{"S": "alice@example.com"},
						"score": map[string]string{"N": "98"},
					},
					{
						"pk":    map[string]string{"S": "USER#2"},
						"sk":    map[string]string{"S": "PROFILE"},
						"email": map[string]string{"S": "bob@example.com"},
						"score": map[string]string{"N": "74"},
					},
				},
			})
		case strings.HasSuffix(target, ".ExecuteStatement"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"Items": []map[string]interface{}{
					{
						"pk":    map[string]string{"S": "USER#1"},
						"email": map[string]string{"S": "alice@example.com"},
					},
				},
			})
		case strings.HasSuffix(target, ".PutItem"),
			strings.HasSuffix(target, ".DeleteItem"),
			strings.HasSuffix(target, ".CreateTable"),
			strings.HasSuffix(target, ".DeleteTable"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{})
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "unhandled target " + target})
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestDynamoDBDriverEndToEnd(t *testing.T) {
	srv := startMockDynamoDBServer(t)

	attemptCtx, cancelAttempt := context.WithCancel(context.Background())
	driver := NewDynamoDB(attemptCtx, Config{
		Host: srv.URL,
		Db:   "ap-southeast-1",
	})
	defer driver.Close()

	caps := driver.Capabilities()
	if err := caps.Validate(); err != nil {
		t.Fatalf("Capabilities().Validate() error = %v", err)
	}
	if caps.Engine != database.DriverDynamoDB || !caps.Tables {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	if err := driver.Connect(attemptCtx); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	// Cancel connect attempt context immediately to verify post-connect resilience.
	cancelAttempt()

	if err := driver.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}

	info, err := driver.GetDatabaseInfo()
	if err != nil || info.Engine != "DynamoDB" || info.Database != "ap-southeast-1" {
		t.Fatalf("GetDatabaseInfo() = %+v, %v", info, err)
	}

	regions, err := driver.GetSchemas()
	if err != nil || len(regions) < 5 || regions[0] != "ap-southeast-1" {
		t.Fatalf("GetSchemas() = %v, %v", regions, err)
	}

	objects, err := driver.ListObjects(context.Background(), database.ObjectFilter{Schema: "ap-southeast-1"})
	if err != nil || len(objects) != 2 || !strings.Contains(objects[1].Description, "PK: pk") {
		t.Fatalf("ListObjects() = %+v, %v", objects, err)
	}

	indices, err := driver.GetIndices(database.Table{Schema: "ap-southeast-1", Name: "users"})
	if err != nil || len(indices) != 2 || !indices[0].IsPrimary || indices[1].Name != "email-index" {
		t.Fatalf("GetIndices() = %+v, %v", indices, err)
	}

	count, err := driver.CountCollectionData(database.Table{Schema: "ap-southeast-1", Name: "users"})
	if err != nil || count != 2 {
		t.Fatalf("CountCollectionData() = %d, %v", count, err)
	}

	structures, rows, err := driver.GetCollectionData(database.Table{Schema: "ap-southeast-1", Name: "users", Limit: 50})
	if err != nil || len(rows) != 2 || len(structures) < 4 {
		t.Fatalf("GetCollectionData() = %d cols, %d rows, %v", len(structures), len(rows), err)
	}

	res, err := driver.ExecuteQuery(context.Background(), `SELECT * FROM "users" WHERE pk = 'USER#1'`, database.QueryOptions{})
	if err != nil || len(res.Rows) != 1 || res.Rows[0]["email"] != "alice@example.com" {
		t.Fatalf("ExecuteQuery() = %+v, %v", res, err)
	}

	var buf bytes.Buffer
	stats, err := driver.ExportTable(context.Background(), database.TableExportRequest{
		Table: database.Table{Schema: "ap-southeast-1", Name: "users"},
		Options: database.ExportOptions{
			Format: database.ExportFormatJSON,
		},
	}, &buf)
	if err != nil || stats.Rows != 2 {
		t.Fatalf("ExportTable() = %+v, %v", stats, err)
	}

	if IsWriteStatement(`SELECT * FROM "users"`) {
		t.Fatalf("SELECT should be read-only")
	}
	if !IsWriteStatement(`INSERT INTO "users" VALUE {'pk': '1'}`) {
		t.Fatalf("INSERT should be write")
	}
}
