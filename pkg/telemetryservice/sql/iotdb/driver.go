package iotdb

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
	"github.com/edgenesis/shifu/pkg/logger"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/template"
)

// DBHelper implements Shifu's SQL sink driver contract for Apache IoTDB.
// Model selects the Table-model or Tree-model writer.
type DBHelper struct {
	Settings *v1alpha1.SQLConnectionSetting
	Model    Model

	now    func() time.Time
	openFn func(context.Context, *v1alpha1.SQLConnectionSetting, Model) (session, error)
	conn   session
}

var _ template.DBDriver = (*DBHelper)(nil)

// ConnectToDB opens the IoTDB session and detects the server timestamp
// precision. The session is reused by InsertDataToDB and closed by SendToDB.
func (db *DBHelper) ConnectToDB(ctx context.Context) error {
	if db.conn != nil {
		return nil
	}
	if db.Settings == nil {
		return errors.New("IoTDB: sqlConnectionSetting is required")
	}
	model, err := resolveModel(db.Model)
	if err != nil {
		return err
	}
	openFn := db.openFn
	if openFn == nil {
		openFn = openSession
	}
	conn, err := openFn(ctx, db.Settings, model)
	if err != nil {
		return err
	}
	db.conn = conn
	return nil
}

// InsertDataToDB writes one telemetry payload using an already-open session.
// The timestamp is the TelemetryService receive time; the current request
// contract does not carry a separate device collection timestamp.
func (db *DBHelper) InsertDataToDB(ctx context.Context, deviceName string, rawData []byte) error {
	if db.conn == nil {
		return errors.New("IoTDB: not connected")
	}
	if strings.TrimSpace(deviceName) == "" {
		return errors.New("IoTDB: device identity must not be empty")
	}
	now := time.Now
	if db.now != nil {
		now = db.now
	}
	if err := db.conn.Write(ctx, deviceName, rawData, now().UTC()); err != nil {
		return err
	}
	return nil
}

// SendToDB connects, writes one payload, and always closes the IoTDB session.
func (db *DBHelper) SendToDB(ctx context.Context, deviceName string, rawData []byte) error {
	if err := db.ConnectToDB(ctx); err != nil {
		logger.Errorf("IoTDB: connect failed: %v", err)
		return err
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Errorf("IoTDB: close session failed: %v", err)
		}
	}()

	if err := db.InsertDataToDB(ctx, deviceName, rawData); err != nil {
		logger.Errorf("IoTDB: send failed for device %s: %v", deviceName, err)
		return err
	}
	logger.Infof("IoTDB: telemetry sent for device %s using %s model", deviceName, db.effectiveModel())
	return nil
}

// Close closes the active session, if any.
func (db *DBHelper) Close() error {
	if db.conn == nil {
		return nil
	}
	conn := db.conn
	db.conn = nil
	return conn.Close()
}

func (db *DBHelper) effectiveModel() Model {
	if db.Model == "" {
		return ModelTable
	}
	return db.Model
}
