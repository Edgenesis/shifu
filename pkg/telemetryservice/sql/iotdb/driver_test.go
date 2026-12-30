package iotdb

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
)

type writerCall struct {
	deviceName string
	rawData    []byte
	at         time.Time
}

type fakeWriterSession struct {
	calls    []writerCall
	writeErr error
	closed   bool
}

func (s *fakeWriterSession) Write(ctx context.Context, deviceName string, rawData []byte, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.calls = append(s.calls, writerCall{
		deviceName: deviceName,
		rawData:    append([]byte(nil), rawData...),
		at:         at,
	})
	return s.writeErr
}

func (s *fakeWriterSession) Close() error {
	s.closed = true
	return nil
}

func TestDBHelperSendToDB(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 4, 5, 123456789, time.FixedZone("CST", 8*60*60))
	fakeSession := &fakeWriterSession{}
	var openedModel Model
	db := &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{
			ServerAddress: stringPtr("iotdb:6667"),
			DBName:        stringPtr("shifu"),
			DBTable:       stringPtr("telemetry"),
		},
		Model: ModelTree,
		now:   func() time.Time { return now },
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			openedModel = model
			return fakeSession, nil
		},
	}
	if err := db.SendToDB(context.Background(), "edge-1", []byte("hello")); err != nil {
		t.Fatalf("SendToDB() returned error: %v", err)
	}
	if openedModel != ModelTree {
		t.Fatalf("opened model = %q, want %q", openedModel, ModelTree)
	}
	if len(fakeSession.calls) != 1 {
		t.Fatalf("write calls = %d, want 1", len(fakeSession.calls))
	}
	call := fakeSession.calls[0]
	if call.deviceName != "edge-1" {
		t.Fatalf("deviceName = %q, want edge-1", call.deviceName)
	}
	if string(call.rawData) != "hello" {
		t.Fatalf("rawData = %q, want hello", call.rawData)
	}
	if !call.at.Equal(now.UTC()) {
		t.Fatalf("at = %v, want %v", call.at, now.UTC())
	}
	if !fakeSession.closed {
		t.Fatal("session was not closed")
	}
	if db.conn != nil {
		t.Fatal("DBHelper kept the session after SendToDB")
	}
}

func TestDBHelperDefaultModelIsTable(t *testing.T) {
	var openedModel Model
	db := &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{},
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			openedModel = model
			return &fakeWriterSession{}, nil
		},
	}
	if err := db.ConnectToDB(context.Background()); err != nil {
		t.Fatalf("ConnectToDB() returned error: %v", err)
	}
	defer db.Close()
	if openedModel != ModelTable {
		t.Fatalf("opened model = %q, want %q", openedModel, ModelTable)
	}
}

func TestDBHelperErrors(t *testing.T) {
	if err := (&DBHelper{}).ConnectToDB(context.Background()); err == nil {
		t.Fatal("ConnectToDB() accepted nil settings")
	}
	if err := (&DBHelper{Settings: &v1alpha1.SQLConnectionSetting{}, Model: Model("bogus")}).ConnectToDB(context.Background()); err == nil {
		t.Fatal("ConnectToDB() accepted an unknown model")
	}
	openErr := errors.New("open failed")
	db := &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{},
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			return nil, openErr
		},
	}
	if err := db.SendToDB(context.Background(), "edge-1", []byte("hello")); !errors.Is(err, openErr) {
		t.Fatalf("SendToDB() error = %v, want %v", err, openErr)
	}

	if err := (&DBHelper{}).InsertDataToDB(context.Background(), "edge-1", []byte("hello")); err == nil {
		t.Fatal("InsertDataToDB() succeeded without a connection")
	}

	fakeSession := &fakeWriterSession{writeErr: errors.New("write failed")}
	db = &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{},
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			return fakeSession, nil
		},
	}
	if err := db.SendToDB(context.Background(), "edge-1", []byte("hello")); err == nil {
		t.Fatal("SendToDB() succeeded on write error")
	}
	if !fakeSession.closed {
		t.Fatal("session was not closed on write error")
	}
}

func TestDBHelperConnectIsIdempotent(t *testing.T) {
	fakeSession := &fakeWriterSession{}
	opens := 0
	db := &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{},
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			opens++
			return fakeSession, nil
		},
	}
	if err := db.ConnectToDB(context.Background()); err != nil {
		t.Fatalf("ConnectToDB() returned error: %v", err)
	}
	if err := db.ConnectToDB(context.Background()); err != nil {
		t.Fatalf("second ConnectToDB() returned error: %v", err)
	}
	if opens != 1 {
		t.Fatalf("open calls = %d, want 1", opens)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close() returned error: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("second Close() returned error: %v", err)
	}
}

func TestDBHelperInsertRejectsEmptyDevice(t *testing.T) {
	fakeSession := &fakeWriterSession{}
	db := &DBHelper{
		Settings: &v1alpha1.SQLConnectionSetting{},
		openFn: func(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
			return fakeSession, nil
		},
	}
	if err := db.ConnectToDB(context.Background()); err != nil {
		t.Fatalf("ConnectToDB() returned error: %v", err)
	}
	defer db.Close()
	if err := db.InsertDataToDB(context.Background(), "  ", []byte("hello")); err == nil {
		t.Fatal("InsertDataToDB() accepted an empty device identity")
	}
}
