package iotdb

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
)

const defaultRPCPort = "6667"

// Model identifies which Apache IoTDB data model the sink writes to.
type Model string

const (
	// ModelTable writes to an IoTDB 2.x Table-model table.
	ModelTable Model = "table"
	// ModelTree writes to an IoTDB Tree-model timeseries path.
	ModelTree Model = "tree"
)

type config struct {
	Host     string
	Port     string
	Username string
	Password string
	Database string
	Table    string
}

// ValidateSettings checks the fields shared by both models. The model argument
// enables model-specific validation such as the Tree-model database path.
func ValidateSettings(settings *v1alpha1.SQLConnectionSetting, model Model) error {
	cfg, err := configFromSettings(settings)
	if err != nil {
		return err
	}
	normalized, err := resolveModel(model)
	if err != nil {
		return err
	}
	if normalized == ModelTree {
		if _, err := newTreeLayout(cfg); err != nil {
			return err
		}
	}
	return nil
}

func resolveModel(model Model) (Model, error) {
	switch model {
	case "", ModelTable:
		return ModelTable, nil
	case ModelTree:
		return ModelTree, nil
	default:
		return "", fmt.Errorf("IoTDB: unsupported model %q", model)
	}
}

func configFromSettings(settings *v1alpha1.SQLConnectionSetting) (config, error) {
	if settings == nil {
		return config{}, errors.New("IoTDB: sqlConnectionSetting is required")
	}
	if settings.ServerAddress == nil {
		return config{}, errors.New("IoTDB: serverAddress is required")
	}
	host, port, err := parseServerAddress(*settings.ServerAddress)
	if err != nil {
		return config{}, fmt.Errorf("IoTDB: invalid serverAddress: %w", err)
	}
	database, err := requiredField(settings.DBName, "dbName")
	if err != nil {
		return config{}, err
	}
	table, err := requiredField(settings.DBTable, "dbTable")
	if err != nil {
		return config{}, err
	}
	return config{
		Host:     host,
		Port:     port,
		Username: stringValue(settings.UserName),
		Password: stringValue(settings.Secret),
		Database: database,
		Table:    table,
	}, nil
}

func parseServerAddress(raw string) (string, string, error) {
	address := strings.TrimSpace(raw)
	if address == "" {
		return "", "", errors.New("must not be empty")
	}
	if strings.Contains(address, "://") {
		return "", "", errors.New("must be host:port, not a URL")
	}

	var host, port string
	switch {
	case strings.HasPrefix(address, "[") && strings.HasSuffix(address, "]"):
		host = strings.TrimSuffix(strings.TrimPrefix(address, "["), "]")
		port = defaultRPCPort
	case net.ParseIP(address) != nil:
		host = address
		port = defaultRPCPort
	case !strings.Contains(address, ":"):
		host = address
		port = defaultRPCPort
	default:
		var err error
		host, port, err = net.SplitHostPort(address)
		if err != nil {
			return "", "", err
		}
	}

	host = strings.TrimSpace(host)
	if host == "" {
		return "", "", errors.New("host must not be empty")
	}
	if port == "" {
		return "", "", errors.New("port must not be empty")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", "", fmt.Errorf("port %q must be an integer between 1 and 65535", port)
	}
	return host, port, nil
}

func requiredField(value *string, field string) (string, error) {
	if value == nil {
		return "", fmt.Errorf("IoTDB: %s is required", field)
	}
	result := strings.TrimSpace(*value)
	if result == "" {
		return "", fmt.Errorf("IoTDB: %s must not be empty", field)
	}
	return result, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
