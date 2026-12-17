package iotdb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/apache/iotdb-client-go/v2/client"
)

type treeLayout struct {
	databasePath    string
	measurementNode string
}

type treeWriter struct {
	session   treeSession
	layout    treeLayout
	precision int
}

func newTreeWriter(session treeSession, layout treeLayout, precision int) *treeWriter {
	return &treeWriter{
		session:   session,
		layout:    layout,
		precision: precision,
	}
}

func (w *treeWriter) Write(ctx context.Context, deviceName string, rawData []byte, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	devicePath, err := w.layout.devicePath(deviceName)
	if err != nil {
		return err
	}
	timestamp, err := timestampForPrecision(at, w.precision)
	if err != nil {
		return err
	}
	insertErr := w.insert(devicePath, timestamp, rawData)
	if insertErr == nil {
		return nil
	}
	if !isTimeseriesNotFoundError(insertErr) {
		return fmt.Errorf("IoTDB tree insert failed: %w", insertErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	seriesPath, err := w.layout.seriesPath(deviceName)
	if err != nil {
		return err
	}
	if err := w.createTimeseries(seriesPath); err != nil {
		return fmt.Errorf("IoTDB tree insert failed: %v; create timeseries %s: %w", insertErr, seriesPath, err)
	}
	if err := w.insert(devicePath, timestamp, rawData); err != nil {
		return fmt.Errorf("IoTDB tree insert after creating timeseries failed: %w", err)
	}
	return nil
}

func (w *treeWriter) insert(devicePath string, timestamp int64, rawData []byte) error {
	return w.session.InsertRecord(
		devicePath,
		[]string{w.layout.measurementNode},
		[]client.TSDataType{client.TEXT},
		[]interface{}{string(rawData)},
		timestamp,
	)
}

func (w *treeWriter) createTimeseries(seriesPath string) error {
	sql := fmt.Sprintf("CREATE TIMESERIES %s WITH DATATYPE=TEXT, ENCODING=PLAIN", seriesPath)
	err := w.session.ExecuteNonQueryStatement(sql)
	if err != nil && isAlreadyExistsError(err) {
		return nil
	}
	return err
}

func (w *treeWriter) Close() error {
	return w.session.Close()
}

func newTreeLayout(cfg config) (treeLayout, error) {
	databasePath, err := treeDatabasePath(cfg.Database)
	if err != nil {
		return treeLayout{}, err
	}
	measurement := strings.TrimSpace(cfg.Table)
	if measurement == "" {
		return treeLayout{}, errors.New("IoTDB: dbTable must not be empty")
	}
	measurementNode, err := quoteNode(measurement)
	if err != nil {
		return treeLayout{}, fmt.Errorf("IoTDB: invalid dbTable %q: %w", cfg.Table, err)
	}
	return treeLayout{
		databasePath:    databasePath,
		measurementNode: measurementNode,
	}, nil
}

func (l treeLayout) devicePath(deviceName string) (string, error) {
	if strings.TrimSpace(deviceName) == "" {
		return "", errors.New("IoTDB: device identity must not be empty")
	}
	node, err := quoteNode(deviceName)
	if err != nil {
		return "", fmt.Errorf("IoTDB: invalid device identity %q: %w", deviceName, err)
	}
	return l.databasePath + "." + node, nil
}

func (l treeLayout) seriesPath(deviceName string) (string, error) {
	devicePath, err := l.devicePath(deviceName)
	if err != nil {
		return "", err
	}
	return devicePath + "." + l.measurementNode, nil
}

// treeDatabasePath accepts either "shifu" or "root.shifu" and returns a quoted
// absolute Tree-model database path. The literal root node stays unquoted.
func treeDatabasePath(database string) (string, error) {
	raw := strings.TrimSpace(database)
	if raw == "" {
		return "", errors.New("IoTDB: dbName must not be empty")
	}
	parts := strings.Split(raw, ".")
	if parts[0] != "root" {
		parts = append([]string{"root"}, parts...)
	}
	if len(parts) < 2 {
		return "", errors.New("IoTDB: tree dbName must identify a database below root (for example \"root.shifu\" or \"shifu\")")
	}
	quoted := make([]string, 0, len(parts))
	quoted = append(quoted, "root")
	for _, part := range parts[1:] {
		node, err := quoteNode(part)
		if err != nil {
			return "", fmt.Errorf("IoTDB: invalid dbName %q: %w", database, err)
		}
		quoted = append(quoted, node)
	}
	return strings.Join(quoted, "."), nil
}

func quoteNode(name string) (string, error) {
	if name == "" {
		return "", errors.New("empty path node")
	}
	for _, r := range name {
		if r == '`' || unicode.IsControl(r) {
			return "", errors.New("path node contains a backtick or control character")
		}
	}
	return "`" + name + "`", nil
}

func isTimeseriesNotFoundError(err error) bool {
	execErr, ok := executionError(err)
	if !ok || execErr.Code != 507 {
		return false
	}
	message := strings.ToLower(execErr.Message)
	return strings.Contains(message, "does not exist") && strings.Contains(message, "path")
}

func isAlreadyExistsError(err error) bool {
	execErr, ok := executionError(err)
	if !ok {
		return false
	}
	if execErr.Code == 503 {
		return true
	}
	return strings.Contains(strings.ToLower(execErr.Message), "already exist")
}

func executionError(err error) (*client.ExecutionError, bool) {
	var execErr *client.ExecutionError
	if errors.As(err, &execErr) {
		return execErr, true
	}
	return nil, false
}
