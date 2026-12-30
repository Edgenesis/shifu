package iotdb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
)

const (
	tableDeviceIDColumn = "device_id"
	tablePayloadColumn  = "payload"
)

type tableWriter struct {
	session   tableSession
	table     string
	precision int
}

func newTableWriter(session tableSession, table string, precision int) *tableWriter {
	return &tableWriter{
		session:   session,
		table:     table,
		precision: precision,
	}
}

func (w *tableWriter) Write(ctx context.Context, deviceName string, rawData []byte, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(deviceName) == "" {
		return errors.New("IoTDB: device identity must not be empty")
	}
	tablet, err := buildRelationalTablet(w.table, deviceName, rawData, at, w.precision)
	if err != nil {
		return err
	}
	if err := w.session.Insert(tablet); err != nil {
		return fmt.Errorf("IoTDB table insert failed: %w", err)
	}
	return nil
}

func (w *tableWriter) Close() error {
	return w.session.Close()
}

func buildRelationalTablet(tableName, deviceName string, rawData []byte, at time.Time, precision int) (*client.Tablet, error) {
	timestamp, err := timestampForPrecision(at, precision)
	if err != nil {
		return nil, err
	}
	tablet, err := client.NewRelationalTablet(
		tableName,
		[]*client.MeasurementSchema{
			{Measurement: tableDeviceIDColumn, DataType: client.STRING},
			{Measurement: tablePayloadColumn, DataType: client.TEXT},
		},
		[]client.ColumnCategory{client.TAG, client.FIELD},
		1,
	)
	if err != nil {
		return nil, err
	}
	if err := tablet.SetTimestampAt(timestamp, 0); err != nil {
		return nil, err
	}
	if err := tablet.SetValueAt(deviceName, 0, 0); err != nil {
		return nil, err
	}
	if err := tablet.SetValueAt(string(rawData), 1, 0); err != nil {
		return nil, err
	}
	tablet.RowSize = 1
	return tablet, nil
}
