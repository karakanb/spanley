package factories

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var Organization = factory.New(func(fake *factory.Faker) models.Organization {
	name := fake.Company()
	slug := strings.ToLower(strings.ReplaceAll(fake.Unique().Word(), " ", "-")) + "-" + uuid.NewString()[:6]
	return models.Organization{
		Name:               name,
		Slug:               slug,
		Plan:               "self_hosted",
		TraceStorageDriver: models.StorageDriverDatabase,
		RetentionDays:      90,
		Settings:           db.NewJSON(models.DefaultOrgSettings()),
	}
})

var Device = factory.New(func(fake *factory.Faker) models.Device {
	rawToken := "spanley_dev_" + uuid.NewString()
	sum := sha256.Sum256([]byte(rawToken))
	return models.Device{
		Name:          fake.Word() + "-macbook-pro",
		Hostname:      fake.Word() + ".local",
		OS:            "darwin",
		Arch:          "arm64",
		OSUsername:    "engineer",
		DaemonVersion: "0.1.0",
		TokenPrefix:   rawToken[:16],
		TokenHash:     hex.EncodeToString(sum[:]),
		Scopes:        db.NewJSON(models.AllDeviceScopes()),
		Status:        "active",
		WatchedAgents: db.NewJSON(models.AllAgentTypes()),
		RemoteConfig:  db.NewJSON(models.DefaultDeviceRemoteConfig()),
	}
})
