package model

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/hb1707/ant-godmin/setting"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func isolatedMySQLTestDSN(dsn string) error {
	config, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(config.Addr)
	if err != nil || config.Net != "tcp" || (host != "127.0.0.1" && host != "localhost" && host != "::1") || config.DBName != "plt505_test" {
		return fmt.Errorf("MySQL test requires localhost database plt505_test")
	}
	return nil
}

func TestMySQLTestDSNGuard(t *testing.T) {
	for _, dsn := range []string{"user:pass@tcp(example.com:3306)/plt505_test", "user:pass@tcp(127.0.0.1:3306)/production", "user:pass@unix(/tmp/mysql.sock)/plt505_test"} {
		if isolatedMySQLTestDSN(dsn) == nil {
			t.Fatal("unsafe DSN accepted")
		}
	}
	if err := isolatedMySQLTestDSN("user:pass@tcp(127.0.0.1:3306)/plt505_test"); err != nil {
		t.Fatal(err)
	}
}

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
	if err := isolatedMySQLTestDSN(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := db.Dialector.(*mysql.Dialector); !ok {
		t.Fatal("业务连接必须使用原生 MySQL 方言")
	}
	migrationDB, err := SchemaMigrationDB(db)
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
		if err = migrationDB.AutoMigrate(&preserveTestRow{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := db.Dialector.(*mysql.Dialector); !ok {
		t.Fatal("迁移不得修改业务连接的方言")
	}
	var pNull, pDefault, plainNull string
	if err = db.Raw("SELECT IS_NULLABLE,COLUMN_DEFAULT FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='protected'").Row().Scan(&pNull, &pDefault); err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='plain'").Scan(&plainNull).Error; err != nil {
		t.Fatal(err)
	}
	if pNull != "NO" || strings.Trim(pDefault, "'") != "changed" || plainNull != "YES" {
		t.Fatalf("protected=%s default=%s plain=%s", pNull, pDefault, plainNull)
	}
	if err = migrationDB.Migrator().AlterColumn(&preserveTestRow{}, "Protected"); err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='preserve_test_rows' AND COLUMN_NAME='protected'").Scan(&pNull).Error; err != nil || pNull != "NO" {
		t.Fatalf("direct alter lost NOT NULL %q err=%v", pNull, err)
	}
	if err = db.Exec("DROP TABLE preserve_test_rows").Error; err != nil {
		t.Fatal(err)
	}
	if err = migrationDB.AutoMigrate(&preserveTestRow{}); err != nil {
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
	if err := isolatedMySQLTestDSN(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migrationDB, err := SchemaMigrationDB(db)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err = migrationDB.AutoMigrate(&SysUsers{}); err != nil {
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
	if err = migrationDB.AutoMigrate(&SysUsers{}); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"header_img", "qywx_userid", "wx_union_id"} {
		var nullable string
		if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='sys_users' AND COLUMN_NAME=?", col).Scan(&nullable).Error; err != nil || nullable != "NO" {
			t.Fatalf("existing %s nullable=%s err=%v", col, nullable, err)
		}
	}
}

type unknownMySQLDialect struct{ *mysql.Dialector }

func TestSchemaMigrationRejectsUnknownMySQLDialect(t *testing.T) {
	native := mysql.New(mysql.Config{DSN: "user:pass@tcp(127.0.0.1:3306)/plt505_test", SkipInitializeWithVersion: true}).(*mysql.Dialector)
	db, err := gorm.Open(unknownMySQLDialect{native}, &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SchemaMigrationDB(db); err == nil {
		t.Fatal("未知 MySQL 方言不得静默跳过约束保护")
	}
	if db.Error != nil {
		t.Fatal("迁移会话不得污染业务连接")
	}
}

// 走框架实际启动入口，验证它使用隔离迁移会话而不改变业务方言。
func TestMySQLCreateTablePreservesConstraints(t *testing.T) {
	dsn := os.Getenv("PLT505_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated MySQL")
	}
	if err := isolatedMySQLTestDSN(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: dsn}), &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "lms_", SingularTable: true}})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	previousDB, previousSetting := DB, setting.DB
	DB = db
	setting.DB.PRE = "lms_"
	setting.DB.AUTOMIGRATE = true
	defer func() { DB = previousDB; setting.DB = previousSetting }()
	// 隔离既有基础模型的 MySQL 空库建表兼容问题，只验证迁移入口。
	for _, foundation := range []interface{}{&Files{}, &FilesTemp{}, &Settings{}, &Tables{}, &Fields{}} {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(foundation); err != nil {
			t.Fatal(err)
		}
		for _, field := range statement.Schema.Fields {
			if field.DBName != "id" {
				field.IgnoreMigration = true
				delete(field.TagSettings, "INDEX")
				delete(field.TagSettings, "UNIQUEINDEX")
			}
		}
		if err := db.Exec("CREATE TABLE `" + statement.Schema.Table + "` (id bigint unsigned PRIMARY KEY AUTO_INCREMENT)").Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Exec("CREATE TABLE lms_preserve_test_row (id bigint unsigned PRIMARY KEY AUTO_INCREMENT, protected varchar(64) NOT NULL DEFAULT 'old', plain varchar(64) NOT NULL DEFAULT 'same')").Error; err != nil {
		t.Fatal(err)
	}
	CreateTable(&preserveTestRow{})
	var actual string
	if err = db.Raw("SELECT IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='lms_preserve_test_row' AND COLUMN_NAME='protected'").Scan(&actual).Error; err != nil || actual != "NO" {
		t.Fatalf("启动入口没有保留约束: nullable=%s err=%v", actual, err)
	}
	if _, ok := DB.Dialector.(*mysql.Dialector); !ok {
		t.Fatal("启动迁移不得改变业务方言")
	}
}
