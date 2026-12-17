# Apache IoTDB TelemetryService examples

These examples push deviceShifu telemetry to Apache IoTDB 2.x through the
native TelemetryService SQL endpoint. Two TelemetryService resources are
provided:

- `push-endpoint-iotdb-table`: `dbtype: IoTDB`, using the Table model.
- `push-endpoint-iotdb-tree`: `dbtype: IoTDBTree`, using the Tree model.

## Files

- `deployment/http-deviceshifu-telemetryservice.yaml`: the two TelemetryService
  resources, both using the stock TelemetryService endpoint.
- `deployment/telemetryservice-secret.yaml`: sample `username`/`password`
  Secret. Replace the credentials.
- `deployment/table.sql`: Table-model database and table DDL. Run it with the
  table SQL dialect.
- `deployment/tree.sql`: Tree-model database DDL. Run it with the default tree
  dialect.

## Usage

1. Apply the IoTDB schema. For example:

   ```bash
   start-cli.sh -sql_dialect table -h <iotdb-host> -p 6667 -u root -pw <password> \
     < deployment/table.sql
   start-cli.sh -h <iotdb-host> -p 6667 -u root -pw <password> \
     < deployment/tree.sql
   ```

2. Replace the `serverAddress` and Secret credentials in the YAML files and
   apply them:

   ```bash
   kubectl apply -f deployment/telemetryservice-secret.yaml
   kubectl apply -f deployment/http-deviceshifu-telemetryservice.yaml
   ```

3. Configure deviceShifu telemetry to push to `push-endpoint-iotdb-table` or
   `push-endpoint-iotdb-tree`. The request contract is unchanged; see
   [the deviceShifu telemetry guide](../../docs/design/deviceshifu/telemetry.md).

New Tree-model per-device timeseries are created by the IoTDB driver when the
server has `enable_auto_create_schema=false`; the database itself must exist.
Table-model tables must be pre-created with the supplied DDL. See
[the IoTDB endpoint design](../../docs/design/shifu-framework/telemetry-service-IoTDB.md).
