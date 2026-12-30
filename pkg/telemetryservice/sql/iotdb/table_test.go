package iotdb

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
)

type fakeTableSession struct {
	inserted  []*client.Tablet
	insertErr error
	closed    bool
	queries   int
}

func (s *fakeTableSession) Query(sql string, timeout time.Duration) (queryResult, error) {
	s.queries++
	return nil, errors.New("unexpected query")
}

func (s *fakeTableSession) Insert(tablet *client.Tablet) error {
	s.inserted = append(s.inserted, tablet)
	return s.insertErr
}

func (s *fakeTableSession) Close() error {
	s.closed = true
	return nil
}

func TestBuildRelationalTablet(t *testing.T) {
	at := time.Date(2026, 12, 17, 3, 4, 5, 123456789, time.UTC)
	tablet, err := buildRelationalTablet("telemetry", "edge-1", []byte("hello"), at, 6)
	if err != nil {
		t.Fatalf("buildRelationalTablet() returned error: %v", err)
	}
	measurements := tablet.GetMeasurements()
	if len(measurements) != 2 || measurements[0] != tableDeviceIDColumn || measurements[1] != tablePayloadColumn {
		t.Fatalf("measurements = %v, want [%s %s]", measurements, tableDeviceIDColumn, tablePayloadColumn)
	}
	if tablet.Len() != 1 {
		t.Fatalf("tablet.Len() = %d, want 1", tablet.Len())
	}
	deviceID, err := tablet.GetValueAt(0, 0)
	if err != nil {
		t.Fatalf("GetValueAt(device_id) returned error: %v", err)
	}
	if deviceID != "edge-1" {
		t.Fatalf("device_id = %v, want edge-1", deviceID)
	}
	payload, err := tablet.GetValueAt(1, 0)
	if err != nil {
		t.Fatalf("GetValueAt(payload) returned error: %v", err)
	}
	if payload != "hello" {
		t.Fatalf("payload = %v, want hello", payload)
	}
	rawTimestamp := tablet.GetTimestampBytes()
	if len(rawTimestamp) != 8 {
		t.Fatalf("timestamp bytes length = %d, want 8", len(rawTimestamp))
	}
	gotTimestamp := int64(binary.BigEndian.Uint64(rawTimestamp))
	if want := at.UnixMicro(); gotTimestamp != want {
		t.Fatalf("timestamp = %d, want %d", gotTimestamp, want)
	}
}

func TestBuildRelationalTabletRejectsUnsupportedPrecision(t *testing.T) {
	if _, err := buildRelationalTablet("telemetry", "edge-1", []byte("hello"), time.Now(), 2); err == nil {
		t.Fatal("buildRelationalTablet() accepted precision 2")
	}
}

func TestTableWriterWrite(t *testing.T) {
	at := time.Date(2026, 12, 17, 3, 4, 5, 0, time.UTC)
	session := &fakeTableSession{}
	writer := newTableWriter(session, "telemetry", 3)
	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), at); err != nil {
		t.Fatalf("Write() returned error: %v", err)
	}
	if len(session.inserted) != 1 {
		t.Fatalf("insert count = %d, want 1", len(session.inserted))
	}
	rawTimestamp := session.inserted[0].GetTimestampBytes()
	if len(rawTimestamp) != 8 {
		t.Fatalf("timestamp bytes length = %d, want 8", len(rawTimestamp))
	}
	if got := int64(binary.BigEndian.Uint64(rawTimestamp)); got != at.UnixMilli() {
		t.Fatalf("timestamp = %d, want %d", got, at.UnixMilli())
	}
}

func TestTableWriterWriteErrors(t *testing.T) {
	at := time.Now()
	session := &fakeTableSession{insertErr: errors.New("insert failed")}
	writer := newTableWriter(session, "telemetry", 3)
	if err := writer.Write(context.Background(), "edge-1", []byte("hello"), at); err == nil {
		t.Fatal("Write() succeeded on insert error")
	}

	session = &fakeTableSession{}
	writer = newTableWriter(session, "telemetry", 3)
	if err := writer.Write(context.Background(), "", []byte("hello"), at); err == nil {
		t.Fatal("Write() accepted an empty device identity")
	}
	if len(session.inserted) != 0 {
		t.Fatal("Write() inserted data for an empty device identity")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writer.Write(ctx, "edge-1", []byte("hello"), at); err == nil {
		t.Fatal("Write() succeeded with a canceled context")
	}
	if len(session.inserted) != 0 {
		t.Fatal("Write() inserted data with a canceled context")
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("Close() returned error: %v", err)
	}
	if !session.closed {
		t.Fatal("Close() did not close the session")
	}
}
