package mongodb

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"rollingthunder/pkg/database"
)

func TestMongoDBCapabilitiesAndCommandClassification(t *testing.T) {
	driver := NewMongoDB(context.Background(), Config{Host: "127.0.0.1", Port: "27017", Db: "app"})
	defer driver.Close()

	caps := driver.Capabilities()
	if err := caps.Validate(); err != nil {
		t.Fatalf("Capabilities().Validate() error = %v", err)
	}
	if caps.Engine != database.DriverMongoDB || !caps.Tables || !caps.SSHConnections {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	stmts := SplitCommands("// comment\ndb.users.find({\"active\": true}).limit(10);\n{\"ping\": 1}")
	if len(stmts) != 2 {
		t.Fatalf("SplitCommands() = %v", stmts)
	}

	readCases := []string{
		`db.users.find({"active": true}).limit(25)`,
		`db.users.findOne({"email": "a@b.com"})`,
		`db.users.aggregate([{"$match": {"active": true}}])`,
		`db.users.countDocuments({})`,
		`{"ping": 1}`,
		`{"dbStats": 1}`,
	}
	for _, stmt := range readCases {
		if IsWriteCommand(stmt) {
			t.Fatalf("expected read-only command: %s", stmt)
		}
	}

	writeCases := []string{
		`db.users.insertOne({"name": "alice"})`,
		`db.users.updateOne({"_id": "1"}, {"$set": {"active": false}})`,
		`db.users.deleteOne({"_id": "1"})`,
		`db.users.aggregate([{"$out": "archive"}])`,
		`{"drop": "users"}`,
	}
	for _, stmt := range writeCases {
		if !IsWriteCommand(stmt) {
			t.Fatalf("expected write command: %s", stmt)
		}
	}
}

func TestMongoDBURIAndInference(t *testing.T) {
	m := NewMongoDB(context.Background(), Config{
		Host:     "db.internal",
		Port:     "27017",
		User:     "app",
		Password: "secret",
		Db:       "orders",
	})
	uri := m.buildURI()
	if !strings.HasPrefix(uri, "mongodb://app:secret@db.internal:27017/orders") {
		t.Fatalf("unexpected URI: %s", uri)
	}

	srv := NewMongoDB(context.Background(), Config{
		Host: "mongodb+srv://cluster0.example.mongodb.net/prod",
		Db:   "prod",
	})
	if got := srv.buildURI(); got != "mongodb+srv://cluster0.example.mongodb.net/prod" {
		t.Fatalf("unexpected SRV URI: %s", got)
	}

	oid := bson.NewObjectID()
	docs := []bson.D{
		{
			{Key: "_id", Value: oid},
			{Key: "email", Value: "alice@example.com"},
			{Key: "visits", Value: int32(42)},
			{Key: "meta", Value: bson.D{{Key: "tier", Value: "pro"}}},
			{Key: "createdAt", Value: bson.NewDateTimeFromTime(time.Unix(1700000000, 0).UTC())},
		},
		{
			{Key: "_id", Value: bson.NewObjectID()},
			{Key: "email", Value: "bob@example.com"},
		},
	}
	structures := inferStructuresFromDocs(docs)
	if len(structures) < 5 || structures[0].Name != "_id" || !structures[0].IsPrimary {
		t.Fatalf("unexpected structures: %+v", structures)
	}

	row := docToRow(docs[0])
	if row["_id"] != oid.Hex() {
		t.Fatalf("expected hex ObjectID, got %v", row["_id"])
	}
	if row["meta"] != `{"tier":"pro"}` {
		t.Fatalf("expected JSON encoded nested object, got %v", row["meta"])
	}
}

func TestMongoDBFilterAndSortBuilders(t *testing.T) {
	filter := buildFilterDoc([]database.Filter{
		{Column: "status", Operator: database.FilterEqual, Value: "active"},
		{Column: "age", Operator: database.FilterGreaterEqual, Value: "21"},
		{Column: "name", Operator: database.FilterContains, Value: "ali"},
	})
	if len(filter) != 1 || filter[0].Key != "$and" {
		t.Fatalf("expected $and filter, got %+v", filter)
	}

	sortDoc := buildSortDoc([]database.Sort{
		{Column: "createdAt", Direction: database.SortDescending},
		{Column: "email", Direction: database.SortAscending},
	})
	if len(sortDoc) != 2 || sortDoc[0].Value != int32(-1) || sortDoc[1].Value != int32(1) {
		t.Fatalf("unexpected sort doc: %+v", sortDoc)
	}
}
