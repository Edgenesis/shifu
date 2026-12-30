-- Apache IoTDB 2.x Table-model schema.
-- Run with the table SQL dialect, for example:
--   start-cli.sh -sql_dialect table -h <host> -p 6667 -u root -pw <password>

CREATE DATABASE IF NOT EXISTS shifu;
USE shifu;

CREATE TABLE IF NOT EXISTS "telemetry" (
  "time" TIMESTAMP TIME,
  "device_id" STRING TAG,
  "payload" TEXT FIELD
);
