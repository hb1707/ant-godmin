package model

import (
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"os"
	"testing"
)

type preserveTestRow struct {
	ID        uint   `gorm:"primaryKey"`
	Protected string `gorm:"type:varchar(64);default:'changed';preserveExistingNotNull"`
	Plain     string `gorm:"type:varchar(64);default:'same'"`
}

func TestMySQLPreserveExistingNotNull(t *testing.T) {
	dsn := os.Getenv("PLT505_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated MySQL")
	}
	db, err := gorm.Open(newMySQLDialector(mysql.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err = db.Exec("CREATE TABLE preserve_test_rows (id bigint unsigned PRIMARY KEY AUTO_INCREMENT, protected varchar(64) NOT NULL DEFAULT 'old', plain varchar(64) NOT NULL DEFAULT 'same')").Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP TABLE preserve_test_rows")
	for i := 0; i < 2; i++ {
		if err = db.AutoMigrate(&preserveTestRow{}); err != nil {
			t.Fatal(err)
		}
	}
	var pNull, pDefault, plainNull string
	if err = db.Raw("SELECT IS_NULLABLE,COLUMN_DEFAULT FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='protected'").Row().Scan(&pNull, &pDefault); err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='plain'").Scan(&plainNull).Error; err != nil {
		t.Fatal(err)
	}
	if pNull != "NO" || pDefault != "changed" || plainNull != "YES" {
		t.Fatalf("protected=%s default=%s plain=%s", pNull, pDefault, plainNull)
	}
	if err = db.Migrator().AlterColumn(&preserveTestRow{}, "Protected"); err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='protected'").Scan(&pNull).Error; err != nil || pNull != "NO" {
		t.Fatalf("direct alter lost NOT NULL %q err=%v", pNull, err)
	}
	if err = db.Exec("DROP TABLE preserve_test_rows").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&preserveTestRow{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='protected'").Scan(&pNull).Error; err != nil || pNull != "YES" {
		t.Fatalf("new column should be nullable %q err=%v", pNull, err)
	}
}

func TestMySQLSysUsersPreserveExistingNotNull(t *testing.T) {
	dsn := os.Getenv("PLT505_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated MySQL")
	}
	db, err := gorm.Open(newMySQLDialector(mysql.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err = db.AutoMigrate(&SysUsers{}); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP TABLE sys_users")
	for _, col := range []string{"header_img", "qywx_userid", "wx_union_id"} {
		var nullable string
		if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='sys_users' AND COLUMN_NAME=?", col).Scan(&nullable).Error; err != nil || nullable != "YES" {
			t.Fatalf("new %s nullable=%s err=%v", col, nullable, err)
		}
		if err = db.Exec("ALTER TABLE sys_users MODIFY COLUMN `" + col + "` varchar(100) NOT NULL").Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.AutoMigrate(&SysUsers{}); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"header_img", "qywx_userid", "wx_union_id"} {
		var nullable string
		if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='sys_users' AND COLUMN_NAME=?", col).Scan(&nullable).Error; err != nil || nullable != "NO" {
			t.Fatalf("existing %s nullable=%s err=%v", col, nullable, err)
		}
	}
}
