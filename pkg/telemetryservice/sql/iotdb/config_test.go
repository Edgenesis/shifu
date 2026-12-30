package iotdb

import (
	"testing"

	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
)

func stringPtr(value string) *string {
	return &value
}

func TestParseServerAddress(t *testing.T) {
	tests := []struct {
		name    string
		address string
		host    string
		port    string
		wantErr bool
	}{
		{name: "host and port", address: "127.0.0.1:6667", host: "127.0.0.1", port: "6667"},
		{name: "host defaults port", address: "iotdb.example.com", host: "iotdb.example.com", port: "6667"},
		{name: "ipv6 with port", address: "[::1]:16667", host: "::1", port: "16667"},
		{name: "ipv6 defaults port", address: "::1", host: "::1", port: "6667"},
		{name: "bracketed ipv6 defaults port", address: "[::1]", host: "::1", port: "6667"},
		{name: "empty", address: "  ", wantErr: true},
		{name: "url", address: "http://iotdb:6667", wantErr: true},
		{name: "missing host", address: ":6667", wantErr: true},
		{name: "missing port", address: "localhost:", wantErr: true},
		{name: "non numeric port", address: "localhost:abc", wantErr: true},
		{name: "port out of range", address: "localhost:70000", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host, port, err := parseServerAddress(tt.address)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseServerAddress(%q) succeeded, want error", tt.address)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseServerAddress(%q) returned error: %v", tt.address, err)
			}
			if host != tt.host || port != tt.port {
				t.Fatalf("parseServerAddress(%q) = %q:%q, want %q:%q", tt.address, host, port, tt.host, tt.port)
			}
		})
	}
}

func TestConfigFromSettings(t *testing.T) {
	valid := &v1alpha1.SQLConnectionSetting{
		ServerAddress: stringPtr("iotdb.example.com:6667"),
		UserName:      stringPtr("root"),
		Secret:        stringPtr("root"),
		DBName:        stringPtr("shifu"),
		DBTable:       stringPtr("telemetry"),
	}
	if _, err := configFromSettings(valid); err != nil {
		t.Fatalf("configFromSettings(valid) returned error: %v", err)
	}

	tests := []struct {
		name     string
		settings *v1alpha1.SQLConnectionSetting
	}{
		{name: "nil settings"},
		{name: "nil server address", settings: &v1alpha1.SQLConnectionSetting{}},
		{name: "empty database", settings: &v1alpha1.SQLConnectionSetting{ServerAddress: stringPtr("host:6667"), DBTable: stringPtr("telemetry")}},
		{name: "empty table", settings: &v1alpha1.SQLConnectionSetting{ServerAddress: stringPtr("host:6667"), DBName: stringPtr("shifu")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := configFromSettings(tt.settings); err == nil {
				t.Fatalf("configFromSettings() succeeded, want error")
			}
		})
	}
}

func TestValidateSettings(t *testing.T) {
	base := func(dbName string) *v1alpha1.SQLConnectionSetting {
		return &v1alpha1.SQLConnectionSetting{
			ServerAddress: stringPtr("iotdb:6667"),
			DBName:        stringPtr(dbName),
			DBTable:       stringPtr("telemetry"),
		}
	}
	if err := ValidateSettings(base("shifu"), ModelTable); err != nil {
		t.Fatalf("ValidateSettings(table) returned error: %v", err)
	}
	if err := ValidateSettings(base("shifu"), ModelTree); err != nil {
		t.Fatalf("ValidateSettings(tree simple db) returned error: %v", err)
	}
	if err := ValidateSettings(base("root.shifu"), ModelTree); err != nil {
		t.Fatalf("ValidateSettings(tree root db) returned error: %v", err)
	}
	if err := ValidateSettings(base("shifu"), Model("bogus")); err == nil {
		t.Fatal("ValidateSettings() accepted an unknown model")
	}
	if err := ValidateSettings(base("root"), ModelTree); err == nil {
		t.Fatal("ValidateSettings() accepted a tree database without a database node")
	}
}
