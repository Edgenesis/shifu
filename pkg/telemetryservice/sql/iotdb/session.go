package iotdb

import (
	"context"
	"fmt"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
)

type session interface {
	Write(ctx context.Context, deviceName string, rawData []byte, at time.Time) error
	Close() error
}

type tableSession interface {
	queryer
	Insert(tablet *client.Tablet) error
	Close() error
}

type treeSession interface {
	queryer
	InsertRecord(deviceID string, measurements []string, dataTypes []client.TSDataType, values []interface{}, timestamp int64) error
	ExecuteNonQueryStatement(sql string) error
	Close() error
}

type clientTableSession struct {
	session client.ITableSession
}

func (s *clientTableSession) Query(sql string, timeout time.Duration) (queryResult, error) {
	timeoutMs := timeoutMilliseconds(timeout)
	result, err := s.session.ExecuteQueryStatement(sql, &timeoutMs)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *clientTableSession) Insert(tablet *client.Tablet) error {
	return s.session.Insert(tablet)
}

func (s *clientTableSession) Close() error {
	return s.session.Close()
}

type clientTreeSession struct {
	session *client.Session
}

func (s *clientTreeSession) Query(sql string, timeout time.Duration) (queryResult, error) {
	timeoutMs := timeoutMilliseconds(timeout)
	result, err := s.session.ExecuteQueryStatement(sql, &timeoutMs)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *clientTreeSession) InsertRecord(deviceID string, measurements []string, dataTypes []client.TSDataType, values []interface{}, timestamp int64) error {
	return s.session.InsertRecord(deviceID, measurements, dataTypes, values, timestamp)
}

func (s *clientTreeSession) ExecuteNonQueryStatement(sql string) error {
	return s.session.ExecuteNonQueryStatement(sql)
}

func (s *clientTreeSession) Close() error {
	return s.session.Close()
}

func openSession(ctx context.Context, settings *v1alpha1.SQLConnectionSetting, model Model) (session, error) {
	cfg, err := configFromSettings(settings)
	if err != nil {
		return nil, err
	}
	normalized, err := resolveModel(model)
	if err != nil {
		return nil, err
	}
	timeout, err := operationTimeout(ctx, defaultConnectTimeout)
	if err != nil {
		return nil, err
	}
	timeoutMs := int(timeoutMilliseconds(timeout))

	switch normalized {
	case ModelTable:
		tableConn, err := client.NewTableSession(&client.Config{
			Host:     cfg.Host,
			Port:     cfg.Port,
			UserName: cfg.Username,
			Password: cfg.Password,
			Database: cfg.Database,
			TimeZone: "UTC",
		}, false, timeoutMs)
		if err != nil {
			return nil, fmt.Errorf("IoTDB: open table session: %w", err)
		}
		wrapped := &clientTableSession{session: tableConn}
		precision, err := currentTimestampPrecision(ctx, wrapped)
		if err != nil {
			_ = tableConn.Close()
			return nil, fmt.Errorf("IoTDB: detect timestamp precision: %w", err)
		}
		return newTableWriter(wrapped, cfg.Table, precision), nil

	case ModelTree:
		layout, err := newTreeLayout(cfg)
		if err != nil {
			return nil, err
		}
		treeSession := client.NewSession(&client.Config{
			Host:     cfg.Host,
			Port:     cfg.Port,
			UserName: cfg.Username,
			Password: cfg.Password,
			TimeZone: "UTC",
		})
		if err := treeSession.Open(false, timeoutMs); err != nil {
			return nil, fmt.Errorf("IoTDB: open tree session: %w", err)
		}
		wrapped := &clientTreeSession{session: &treeSession}
		precision, err := currentTimestampPrecision(ctx, wrapped)
		if err != nil {
			_ = treeSession.Close()
			return nil, fmt.Errorf("IoTDB: detect timestamp precision: %w", err)
		}
		return newTreeWriter(wrapped, layout, precision), nil

	default:
		return nil, fmt.Errorf("IoTDB: unsupported model %q", model)
	}
}
