package sql

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/edgenesis/shifu/pkg/deviceshifu/deviceshifubase"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/mysql"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/sqlserver"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/template"
	"github.com/edgenesis/shifu/pkg/telemetryservice/utils"

	"github.com/edgenesis/shifu/pkg/k8s/api/v1alpha1"
	"github.com/edgenesis/shifu/pkg/logger"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/iotdb"
	"github.com/edgenesis/shifu/pkg/telemetryservice/sql/tdengine"
)

func BindSQLServiceHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		logger.Errorf("Error when Read Data From Body, error: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	logger.Infof("requestBody: %s", string(body))
	request := v1alpha1.TelemetryRequest{}

	err = json.Unmarshal(body, &request)
	if err != nil {
		logger.Errorf("Error to Unmarshal request body to struct")
		http.Error(w, "unexpected end of JSON input", http.StatusBadRequest)
		return
	}

	if request.SQLConnectionSetting == nil || request.SQLConnectionSetting.DBType == nil {
		logger.Errorf("empty SQLConnectionSetting or DBType")
		http.Error(w, "Error to send to server", http.StatusBadRequest)
		return
	}

	injectSecret(request.SQLConnectionSetting)

	var dbDriver template.DBDriver

	switch *request.SQLConnectionSetting.DBType {
	case v1alpha1.DBTypeTDengine:
		dbDriver = &tdengine.DBHelper{Settings: request.SQLConnectionSetting}
	case v1alpha1.DBTypeMySQL:
		dbDriver = &mysql.DBHelper{Settings: request.SQLConnectionSetting}
	case v1alpha1.DBTypeSQLServer:
		dbDriver = &sqlserver.DBHelper{Settings: request.SQLConnectionSetting}
	case v1alpha1.DBTypeIoTDB:
		dbDriver = &iotdb.DBHelper{Settings: request.SQLConnectionSetting, Model: iotdb.ModelTable}
	case v1alpha1.DBTypeIoTDBTree:
		dbDriver = &iotdb.DBHelper{Settings: request.SQLConnectionSetting, Model: iotdb.ModelTree}
	default:
		err = fmt.Errorf("UnSupport DB Type")
	}
	if err != nil {
		logger.Errorf("Error to Send to %s, error: %s", *request.SQLConnectionSetting.DBType, err.Error())
		http.Error(w, "Error to send to server", http.StatusBadRequest)
		return
	}

	deviceName := sqlDeviceName(r, &request)
	if deviceName == "" {
		logger.Errorf("empty device name")
		http.Error(w, "Error to send to server", http.StatusBadRequest)
		return
	}

	err = dbDriver.SendToDB(context.TODO(), deviceName, request.RawData)
	if err != nil {
		logger.Errorf("Error to Send to %s, error: %s", *request.SQLConnectionSetting.DBType, err.Error())
		http.Error(w, "Error to send to server", http.StatusBadRequest)
	}
}

func sqlDeviceName(r *http.Request, request *v1alpha1.TelemetryRequest) string {
	deviceName := ""
	if request.Spec != nil && request.Spec.Sku != nil {
		deviceName = strings.TrimSpace(*request.Spec.Sku)
	}
	if headerName := strings.TrimSpace(r.Header.Get(deviceshifubase.DeviceNameHeaderField)); headerName != "" {
		deviceName = headerName
	}
	return deviceName
}

func injectSecret(setting *v1alpha1.SQLConnectionSetting) {
	if setting == nil {
		logger.Warn("empty telemetry service setting.")
		return
	}
	if setting.Secret == nil {
		logger.Warn("empty secret setting.")
		return
	}
	secret, err := utils.GetSecret(*setting.Secret)
	if err != nil {
		logger.Errorf("unable to get secret for telemetry %v, error: %v", *setting.Secret, err)
		return
	}
	pwd, exist := secret[deviceshifubase.PasswordSecretField]
	if !exist {
		logger.Errorf("the %v field not found in telemetry secret", deviceshifubase.PasswordSecretField)
	} else {
		*setting.Secret = pwd
		logger.Info("SQLSetting.Secret load from secret")
	}
	username, exist := secret[deviceshifubase.UsernameSecretField]
	if !exist {
		logger.Errorf("the %v field not found in telemetry secret", deviceshifubase.UsernameSecretField)
		if setting.UserName == nil {
			setting.UserName = new(string)
		}
	} else {
		setting.UserName = &username
		logger.Info("SQLSetting.UserName load from secret")
	}
}
