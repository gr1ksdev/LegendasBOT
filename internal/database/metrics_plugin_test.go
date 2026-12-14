package database

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type metricsProbe struct {
	ID   uint
	Name string
}

func TestDBMetricsPluginRecordsOperations(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:metrics-probe?mode=memory&cache=shared"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Use(metricsPlugin{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&metricsProbe{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&metricsProbe{Name: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	var found metricsProbe
	if err := db.First(&found).Error; err != nil {
		t.Fatal(err)
	}
	var missing metricsProbe
	_ = db.First(&missing, 99999).Error // not_found, não error

	out := metrics.Default.Render()
	for _, want := range []string{
		`db_operations_total{operation="create",result="ok"}`,
		`db_operations_total{operation="query",result="ok"}`,
		`db_operations_total{operation="query",result="not_found"}`,
		`db_operation_duration_seconds_count{operation="query"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
}
