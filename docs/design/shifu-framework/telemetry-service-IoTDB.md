# Telemetry Service IoTDB Endpoint Design

## Introduction

Telemetry Service is a standalone service that allows `deviceShifu` to send
collected telemetry to dedicated endpoints. The SQL endpoint currently selects
a database driver from `SQLConnectionSetting.DBType`. This design adds Apache
IoTDB 2.x support to that SQL endpoint using both the Table model and the Tree
model.

## Design Goals

- Let Telemetry Service push raw telemetry to Apache IoTDB 2.x.
- Support the Table model and the Tree model.
- Reuse the existing `SQLConnectionSetting` and `TelemetryRequest` request
  path.
- Keep device separation deterministic when two devices share a SKU.

## Design Non-Goals

- IoTDB source reads, queries, or a replacement query API.
- JSON field extraction or arbitrary per-field schema mapping.
- Automatic database/table creation for the Table model.
- TLS/mTLS, multi-node cluster sessions, batching, or retry storage.

## Design Details

### DBType values

Two values are added to `v1alpha1.DBType`:

```go
DBTypeIoTDB     DBType = "IoTDB"      // IoTDB 2.x Table model
DBTypeIoTDBTree DBType = "IoTDBTree"  // IoTDB Tree model
```

`dbtype` is already a plain string in the TelemetryService CRD, so no CRD
schema field or generated manifest changes are required. The handler in
`pkg/telemetryservice/sql/telemetryservicesql.go` selects the matching
`iotdb.DBHelper` with `ModelTable` or `ModelTree`.

### Settings mapping

The existing `SQLConnectionSetting` fields are interpreted as follows:

| Field | Table model | Tree model |
| --- | --- | --- |
| `serverAddress` | IoTDB host:port; port defaults to 6667 | Same |
| `username` / `secret` | IoTDB credentials | Same |
| `dbName` | Database name | Database path such as `root.shifu` or `shifu` |
| `dbTable` | Table name | Measurement name |
| `dbtype` | `IoTDB` | `IoTDBTree` |

The implementation uses the official Apache IoTDB Go client
(`github.com/apache/iotdb-client-go/v2`) and implements the existing
`template.DBDriver` contract.

### Device identity

The SQL handler resolves the device identity with:

1. the `Device-Name` request header, if present;
2. otherwise `request.Spec.Sku`.

The header is already set by Shifu's HTTP, MQTT, and OPC UA telemetry paths and
is used by the MinIO endpoint. This change also sets it on the LwM2M telemetry
path. If no identity is available, the handler rejects the request. The
identity is a Table-model `device_id` TAG or a Tree-model path node. `spec.sku`
is not stored separately.

### Table model

The Table model writes one `client.RelationalTablet` per request to a
pre-created table:

```sql
CREATE DATABASE IF NOT EXISTS shifu;
USE shifu;
CREATE TABLE IF NOT EXISTS "telemetry" (
  "time" TIMESTAMP TIME,
  "device_id" STRING TAG,
  "payload" TEXT FIELD
);
```

The tablet contains `device_id` (`STRING TAG`) and `payload` (`TEXT FIELD`);
the implicit time column is set from the request receive time. See
[examples/iotdbTelemetryService/deployment/http-deviceshifu-telemetryservice.yaml](../../../examples/iotdbTelemetryService/deployment/http-deviceshifu-telemetryservice.yaml)
and the SQL files in the same directory.

### Tree model

With `dbName=root.shifu` and `dbTable=telemetry`, a device called `edge-1`
writes to:

```text
root.shifu.`edge-1`.`telemetry`
```

The database must exist. Path nodes are backtick-quoted. If the per-device
timeseries is missing, the handler attempts the insert, recognizes the
missing-timeseries response, runs

```sql
CREATE TIMESERIES root.shifu.`edge-1`.`telemetry` WITH DATATYPE=TEXT, ENCODING=PLAIN
```

and retries once. An "already exists" response is ignored. Servers with
`enable_auto_create_schema=true` create the timeseries directly.

### Timestamps

The request carries no collection-time field, so the receive time is used.
The official Go client sends raw timestamp ticks. To avoid silently storing a
millisecond value on a microsecond/nanosecond server, each new session queries
`SHOW CURRENT_TIMESTAMP` and selects 3, 6, or 9 fractional-second digits as the
server unit. The receive time is converted to that unit before the write.

### Request handling and errors

`BindSQLServiceHandler` validates that `SQLConnectionSetting` and `DBType` are
present, selects the `iotdb.DBHelper`, resolves the device identity, and calls
`SendToDB`. Existing error status behavior is unchanged. The new driver returns
errors for invalid settings, connection failures, missing tables/timeseries,
and permission failures.

## Testing

- Unit tests under `pkg/telemetryservice/sql/iotdb` do not require a real
  IoTDB instance.
- Optional integration tests run when `IOTDB_TEST_ADDRESS` is set and exercise
  both models on a disposable IoTDB 2.x server.
- Handler tests cover both DBType values, missing settings/DBType, and device
  identity selection.
