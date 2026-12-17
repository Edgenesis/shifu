package iotdb

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
)

// Integration tests run only when IOTDB_TEST_ADDRESS is set to a disposable
// IoTDB 2.x server, for example 127.0.0.1:16667. IOTDB_TEST_USERNAME and
// IOTDB_TEST_PASSWORD default to root/root. The tests create uniquely named
// databases and do not drop them, so point them at a disposable instance.
func integrationServer(t *testing.T) (string, string, string) {
	t.Helper()
	address := os.Getenv("IOTDB_TEST_ADDRESS")
	if address == "" {
		t.Skip("set IOTDB_TEST_ADDRESS to run the real IoTDB integration tests")
	}
	username := os.Getenv("IOTDB_TEST_USERNAME")
	if username == "" {
		username = "root"
	}
	password := os.Getenv("IOTDB_TEST_PASSWORD")
	if password == "" {
		password = "root"
	}
	return address, username, password
}

func integrationClientConfig(t *testing.T, address, username, password, database string) *client.Config {
	t.Helper()
	host, port, err := parseServerAddress(address)
	if err != nil {
		t.Fatalf("parse IOTDB_TEST_ADDRESS: %v", err)
	}
	return &client.Config{
		Host:     host,
		Port:     port,
		UserName: username,
		Password: password,
		Database: database,
		TimeZone: "UTC",
	}
}

func createIntegrationTable(t *testing.T, address, username, password, database string) {
	t.Helper()
	admin, err := client.NewTableSession(integrationClientConfig(t, address, username, password, ""), false, 10000)
	if err != nil {
		t.Fatalf("open admin table session: %v", err)
	}
	defer admin.Close()
	if err := admin.ExecuteNonQueryStatement(fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %q", database)); err != nil {
		t.Fatalf("create table-model database %s: %v", database, err)
	}

	session, err := client.NewTableSession(integrationClientConfig(t, address, username, password, database), false, 10000)
	if err != nil {
		t.Fatalf("open table session on %s: %v", database, err)
	}
	defer session.Close()
	const createTable = `CREATE TABLE IF NOT EXISTS "telemetry" ("time" TIMESTAMP TIME, "device_id" STRING TAG, "payload" TEXT FIELD)`
	if err := session.ExecuteNonQueryStatement(createTable); err != nil {
		t.Fatalf("create table: %v", err)
	}
}

func createIntegrationTreeDatabase(t *testing.T, address, username, password, database string) {
	t.Helper()
	session := client.NewSession(integrationClientConfig(t, address, username, password, ""))
	if err := session.Open(false, 10000); err != nil {
		t.Fatalf("open tree session: %v", err)
	}
	defer session.Close()
	if err := session.ExecuteNonQueryStatement("CREATE DATABASE root." + database); err != nil {
		t.Fatalf("create tree database: %v", err)
	}
}

func integrationSettings(address, username, password, database, table string) *v1alpha1.SQLConnectionSetting {
	return &v1alpha1.SQLConnectionSetting{
		ServerAddress: &address,
		UserName:      &username,
		Secret:        &password,
		DBName:        &database,
		DBTable:       &table,
	}
}

func assertTimeNear(t *testing.T, got, want time.Time) {
	t.Helper()
	delta := got.Sub(want)
	if delta < 0 {
		delta = -delta
	}
	if delta > 2*time.Millisecond {
		t.Fatalf("stored time %s differs from %s by %s (wrong timestamp unit?)", got, want, delta)
	}
}

func TestIntegrationTableModel(t *testing.T) {
	address, username, password := integrationServer(t)
	suffix := fmt.Sprintf("shifu_it_table_%d", time.Now().UnixNano())
	createIntegrationTable(t, address, username, password, suffix)

	at := time.Date(2026, 12, 17, 3, 4, 5, 123456789, time.UTC)
	helper := &DBHelper{
		Settings: integrationSettings(address, username, password, suffix, "telemetry"),
		Model:    ModelTable,
		now:      func() time.Time { return at },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, item := range []struct {
		device  string
		payload string
	}{
		{device: "device-a", payload: "table-payload-a"},
		{device: "device-b", payload: "table-payload-b"},
	} {
		if err := helper.SendToDB(ctx, item.device, []byte(item.payload)); err != nil {
			t.Fatalf("SendToDB(%s) returned error: %v", item.device, err)
		}
	}

	session, err := client.NewTableSession(integrationClientConfig(t, address, username, password, suffix), false, 10000)
	if err != nil {
		t.Fatalf("open query table session: %v", err)
	}
	defer session.Close()
	timeout := int64(5000)
	ds, err := session.ExecuteQueryStatement(`SELECT "time", "device_id", "payload" FROM "telemetry"`, &timeout)
	if err != nil {
		t.Fatalf("query table telemetry: %v", err)
	}
	defer ds.Close()
	rows := make(map[string]string)
	for {
		ok, err := ds.Next()
		if err != nil {
			t.Fatalf("read table result: %v", err)
		}
		if !ok {
			break
		}
		device, err := ds.GetString("device_id")
		if err != nil {
			t.Fatalf("read device_id: %v", err)
		}
		payload, err := ds.GetString("payload")
		if err != nil {
			t.Fatalf("read payload: %v", err)
		}
		storedAt, err := ds.GetTimestampByIndex(1)
		if err != nil {
			t.Fatalf("read time: %v", err)
		}
		assertTimeNear(t, storedAt, at)
		rows[device] = payload
	}
	if len(rows) != 2 || rows["device-a"] != "table-payload-a" || rows["device-b"] != "table-payload-b" {
		t.Fatalf("table rows = %v, want device-a and device-b with distinct payloads", rows)
	}
}

func TestIntegrationTreeModel(t *testing.T) {
	address, username, password := integrationServer(t)
	suffix := fmt.Sprintf("shifu_it_tree_%d", time.Now().UnixNano())
	createIntegrationTreeDatabase(t, address, username, password, suffix)
	database := "root." + suffix

	at := time.Date(2026, 12, 17, 3, 4, 5, 123456789, time.UTC)
	helper := &DBHelper{
		Settings: integrationSettings(address, username, password, database, "telemetry"),
		Model:    ModelTree,
		now:      func() time.Time { return at },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, item := range []struct {
		device  string
		payload string
	}{
		{device: "device-a", payload: "tree-payload-a"},
		{device: "device-b", payload: "tree-payload-b"},
	} {
		if err := helper.SendToDB(ctx, item.device, []byte(item.payload)); err != nil {
			t.Fatalf("SendToDB(%s) returned error: %v", item.device, err)
		}
	}

	session := client.NewSession(integrationClientConfig(t, address, username, password, ""))
	if err := session.Open(false, 10000); err != nil {
		t.Fatalf("open query tree session: %v", err)
	}
	defer session.Close()
	timeout := int64(5000)
	for _, item := range []struct {
		device  string
		payload string
	}{
		{device: "device-a", payload: "tree-payload-a"},
		{device: "device-b", payload: "tree-payload-b"},
	} {
		query := fmt.Sprintf("SELECT `telemetry` AS payload FROM %s.`%s`", database, item.device)
		ds, err := session.ExecuteQueryStatement(query, &timeout)
		if err != nil {
			t.Fatalf("query tree telemetry for %s: %v", item.device, err)
		}
		found := false
		for {
			ok, err := ds.Next()
			if err != nil {
				ds.Close()
				t.Fatalf("read tree result for %s: %v", item.device, err)
			}
			if !ok {
				break
			}
			payload, err := ds.GetString("payload")
			if err != nil {
				ds.Close()
				t.Fatalf("read tree payload for %s: %v", item.device, err)
			}
			storedAt, err := ds.GetTimestampByIndex(1)
			if err != nil {
				ds.Close()
				t.Fatalf("read tree time for %s: %v", item.device, err)
			}
			assertTimeNear(t, storedAt, at)
			if payload != item.payload {
				ds.Close()
				t.Fatalf("tree payload for %s = %q, want %q", item.device, payload, item.payload)
			}
			found = true
		}
		ds.Close()
		if !found {
			t.Fatalf("no tree row found for %s", item.device)
		}
	}
}
