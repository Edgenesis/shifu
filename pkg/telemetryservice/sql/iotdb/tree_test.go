package iotdb

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
)

type treeInsertCall struct {
	deviceID     string
	measurements []string
	dataTypes    []client.TSDataType
	values       []interface{}
	timestamp    int64
}

type fakeTreeSession struct {
	insertCalls []treeInsertCall
	insertErrs  []error
	insertFn    func(call treeInsertCall) error
	createCalls []string
	createErrs  []error
	closed      bool
	queries     int
}

func (s *fakeTreeSession) Query(sql string, timeout time.Duration) (queryResult, error) {
	s.queries++
	return nil, errors.New("unexpected query")
}

func (s *fakeTreeSession) InsertRecord(deviceID string, measurements []string, dataTypes []client.TSDataType, values []interface{}, timestamp int64) error {
	call := treeInsertCall{
		deviceID:     deviceID,
		measurements: append([]string(nil), measurements...),
		dataTypes:    append([]client.TSDataType(nil), dataTypes...),
		values:       append([]interface{}(nil), values...),
		timestamp:    timestamp,
	}
	s.insertCalls = append(s.insertCalls, call)
	if s.insertFn != nil {
		return s.insertFn(call)
	}
	if len(s.insertErrs) == 0 {
		return nil
	}
	err := s.insertErrs[0]
	s.insertErrs = s.insertErrs[1:]
	return err
}

func (s *fakeTreeSession) ExecuteNonQueryStatement(sql string) error {
	s.createCalls = append(s.createCalls, sql)
	if len(s.createErrs) == 0 {
		return nil
	}
	err := s.createErrs[0]
	s.createErrs = s.createErrs[1:]
	return err
}

func (s *fakeTreeSession) Close() error {
	s.closed = true
	return nil
}

func TestTreeDatabasePath(t *testing.T) {
	tests := []struct {
		name     string
		database string
		want     string
		wantErr  bool
	}{
		{name: "simple name", database: "shifu", want: "root.`shifu`"},
		{name: "root prefix", database: "root.shifu", want: "root.`shifu`"},
		{name: "nested database", database: "root.factory.shifu", want: "root.`factory`.`shifu`"},
		{name: "implicit nested database", database: "factory.shifu", want: "root.`factory`.`shifu`"},
		{name: "root only", database: "root", wantErr: true},
		{name: "empty", database: "", wantErr: true},
		{name: "empty node", database: "root.", wantErr: true},
		{name: "backtick", database: "root.bad`name", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := treeDatabasePath(tt.database)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("treeDatabasePath(%q) succeeded, want error", tt.database)
				}
				return
			}
			if err != nil {
				t.Fatalf("treeDatabasePath(%q) returned error: %v", tt.database, err)
			}
			if got != tt.want {
				t.Fatalf("treeDatabasePath(%q) = %q, want %q", tt.database, got, tt.want)
			}
		})
	}
}

func TestNewTreeLayout(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	if layout.databasePath != "root.`shifu`" {
		t.Fatalf("databasePath = %q, want root.`shifu`", layout.databasePath)
	}
	if layout.measurementNode != "`telemetry`" {
		t.Fatalf("measurementNode = %q, want `telemetry`", layout.measurementNode)
	}
	devicePath, err := layout.devicePath("edge-1")
	if err != nil {
		t.Fatalf("devicePath() returned error: %v", err)
	}
	if devicePath != "root.`shifu`.`edge-1`" {
		t.Fatalf("devicePath() = %q, want root.`shifu`.`edge-1`", devicePath)
	}
	seriesPath, err := layout.seriesPath("edge-1")
	if err != nil {
		t.Fatalf("seriesPath() returned error: %v", err)
	}
	if seriesPath != "root.`shifu`.`edge-1`.`telemetry`" {
		t.Fatalf("seriesPath() = %q, want root.`shifu`.`edge-1`.`telemetry`", seriesPath)
	}
	if _, err := layout.devicePath("bad`device"); err == nil {
		t.Fatal("devicePath() accepted a backtick")
	}
}

func TestTreeWriterCreatesMissingTimeseriesAndRetries(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	missing := &client.ExecutionError{
		Code:    507,
		Message: "Fail to insert measurements [telemetry] caused by [Path [root.`shifu`.`edge-1`.`telemetry`] does not exist]",
	}
	session := &fakeTreeSession{insertErrs: []error{missing, nil}}
	writer := newTreeWriter(session, layout, 3)
	at := time.Date(2026, 12, 17, 3, 4, 5, 0, time.UTC)

	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), at); err != nil {
		t.Fatalf("Write() returned error: %v", err)
	}
	if len(session.insertCalls) != 2 {
		t.Fatalf("insert calls = %d, want 2", len(session.insertCalls))
	}
	first := session.insertCalls[0]
	if first.deviceID != "root.`shifu`.`edge-1`" {
		t.Fatalf("deviceID = %q, want root.`shifu`.`edge-1`", first.deviceID)
	}
	if !reflect.DeepEqual(first.measurements, []string{"`telemetry`"}) {
		t.Fatalf("measurements = %v, want [`telemetry`]", first.measurements)
	}
	if !reflect.DeepEqual(first.dataTypes, []client.TSDataType{client.TEXT}) {
		t.Fatalf("dataTypes = %v, want [TEXT]", first.dataTypes)
	}
	if !reflect.DeepEqual(first.values, []interface{}{"hello"}) {
		t.Fatalf("values = %v, want [hello]", first.values)
	}
	if first.timestamp != at.UnixMilli() {
		t.Fatalf("timestamp = %d, want %d", first.timestamp, at.UnixMilli())
	}
	wantSQL := "CREATE TIMESERIES root.`shifu`.`edge-1`.`telemetry` WITH DATATYPE=TEXT, ENCODING=PLAIN"
	if len(session.createCalls) != 1 || session.createCalls[0] != wantSQL {
		t.Fatalf("create calls = %v, want [%s]", session.createCalls, wantSQL)
	}
}

func TestTreeWriterAlreadyExistsIsIgnored(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	missing := &client.ExecutionError{Code: 507, Message: "Path [root.`shifu`.`edge-1`.`telemetry`] does not exist"}
	alreadyExists := &client.ExecutionError{Code: 503, Message: "Path [root.`shifu`.`edge-1`.`telemetry`] already exist"}
	session := &fakeTreeSession{
		insertErrs: []error{missing, nil},
		createErrs: []error{alreadyExists},
	}
	writer := newTreeWriter(session, layout, 3)
	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), time.Now()); err != nil {
		t.Fatalf("Write() returned error: %v", err)
	}
	if len(session.insertCalls) != 2 || len(session.createCalls) != 1 {
		t.Fatalf("insert calls = %d, create calls = %d, want 2 and 1", len(session.insertCalls), len(session.createCalls))
	}
}

func TestTreeWriterDoesNotCreateForOtherErrors(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	session := &fakeTreeSession{insertErrs: []error{errors.New("type mismatch")}}
	writer := newTreeWriter(session, layout, 3)
	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), time.Now()); err == nil {
		t.Fatal("Write() succeeded on an unrelated error")
	}
	if len(session.createCalls) != 0 {
		t.Fatalf("create timeseries was called %d times, want 0", len(session.createCalls))
	}
}

func TestTreeWriterWriteValidation(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	session := &fakeTreeSession{}
	writer := newTreeWriter(session, layout, 3)
	if err := writer.Write(context.Background(), "", []byte("hello"), time.Now()); err == nil {
		t.Fatal("Write() accepted an empty device identity")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writer.Write(ctx, "edge-1", []byte("hello"), time.Now()); err == nil {
		t.Fatal("Write() succeeded with a canceled context")
	}
	if len(session.insertCalls) != 0 {
		t.Fatal("Write() inserted data for invalid input")
	}
}

func TestTreeWriterCreateFailureIsReported(t *testing.T) {
	layout, err := newTreeLayout(config{Database: "root.shifu", Table: "telemetry"})
	if err != nil {
		t.Fatalf("newTreeLayout() returned error: %v", err)
	}
	missing := &client.ExecutionError{Code: 507, Message: "Path [root.`shifu`.`edge-1`.`telemetry`] does not exist"}
	session := &fakeTreeSession{
		insertErrs: []error{missing},
		createErrs: []error{errors.New("permission denied")},
	}
	writer := newTreeWriter(session, layout, 3)
	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), time.Now()); err == nil {
		t.Fatal("Write() succeeded when creating the timeseries failed")
	}
	if len(session.insertCalls) != 1 {
		t.Fatalf("insert calls = %d, want 1", len(session.insertCalls))
	}
}
