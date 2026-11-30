package model

import (
	"database/sql"
	"errors"
	"fmt"
	log2 "log"
	"os"
	"strings"
	"time"

	"github.com/hb1707/ant-godmin/pkg/log"
	"github.com/hb1707/ant-godmin/setting"
	"github.com/hb1707/exfun/fun"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

var (
	sqlDB *sql.DB
	DB    *gorm.DB
	CHDB  *gorm.DB

	err error
)

type DatelineMap struct {
	Str string `json:"str"`
}

type TableBase struct {
	Id                 uint                   `json:"id" form:"id" gorm:"primaryKey;autoIncrement;"`
	CreatedAt          time.Time              `json:"created_at" gorm:"column:created_at;type:timestamp;autoCreateTime"`
	UpdatedAt          time.Time              `json:"updated_at" gorm:"column:updated_at;type:timestamp;autoUpdateTime"`
	DeletedAt          gorm.DeletedAt         `json:"-" gorm:"index;type:timestamp"` // 删除时间
	DB                 *gorm.DB               `json:"-" form:"-" gorm:"-"`
	Req                interface{}            `json:"-" form:"-" gorm:"-"`
	Data               map[string]interface{} `json:"-" form:"-" gorm:"-"`
	updateByFieldName  string                 `json:"-" form:"-" gorm:"-"`
	updateByFieldValue interface{}            `json:"-" form:"-" gorm:"-"`
	Limit              int                    `json:"-" form:"-" gorm:"-"`
	Page               int                    `json:"-" form:"-" gorm:"-"`
}

type AbsoluteTimeTableBase struct {
	TableBase

	CreatedAt time.Time      `json:"created_at" form:"created_at" gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time      `json:"updated_at" form:"updated_at" gorm:"column:updated_at;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"column:deleted_at;index"`
}

func InitDB() {
	if setting.DB.DRIVER == "mysql" {
		FieldTypeMap[FieldTypeBool] = "tinyint"
		FieldTypeMap[FieldTypeTime] = "datetime"
		FieldTypeMap[FieldTypeJson] = "json"
	}
	if DB == nil && setting.DB.HOST != "" {
		OpenDB()
	}
}

// OpenDB 初始化 MySQL 数据库连接
func OpenDB() {
	var logLevel = logger.Silent
	if setting.App.RUNMODE == "dev" {
		logLevel = logger.Info
	}

	newLogger := logger.New(
		log2.New(os.Stdout, "\r\n", log2.LstdFlags), // io writer
		logger.Config{
			SlowThreshold: time.Second, // Slow SQL threshold
			LogLevel:      logLevel,    // Log level
			Colorful:      true,        // Disable color
		},
	)
	confDB := setting.DB
	if confDB.DRIVER == "postgres" {
		dsn := fmt.Sprintf("host=%s port=%s user=%s dbname=%s password=%s sslmode=disable TimeZone=Asia/Shanghai",
			confDB.HOST,
			confDB.PORT,
			confDB.USERNAME,
			confDB.DATABASE,
			confDB.PASSWORD,
		)
		DB, err = gorm.Open(newPostgresDialector(postgres.Config{DSN: dsn}), &gorm.Config{Logger: newLogger, NamingStrategy: schema.NamingStrategy{
			TablePrefix:   confDB.PRE,
			SingularTable: true,
		}})
		if err != nil {
			log.Fatal(err, 3)
		}
	} else {
		dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
			confDB.USERNAME,
			confDB.PASSWORD,
			confDB.HOST,
			confDB.PORT,
			confDB.DATABASE)
		DB, err = gorm.Open(mysql.New(mysql.Config{
			DSN:                       dsn,   // DSN data source name
			DefaultStringSize:         256,   // string 类型字段的默认长度
			DisableDatetimePrecision:  true,  // 禁用 datetime 精度，MySQL 5.6 之前的数据库不支持
			DontSupportRenameIndex:    true,  // 重命名索引时采用删除并新建的方式，MySQL 5.7 之前的数据库和 MariaDB 不支持重命名索引
			DontSupportRenameColumn:   true,  // 用 `change` 重命名列，MySQL 8 之前的数据库和 MariaDB 不支持重命名列
			SkipInitializeWithVersion: false, // 根据当前 MySQL 版本自动配置
		}), &gorm.Config{Logger: newLogger, NamingStrategy: schema.NamingStrategy{
			TablePrefix:   confDB.PRE,
			SingularTable: true,
		}})

		if err != nil {
			log.Fatal(err, 3)
		}
	}

	sqlDB, err = DB.DB()
	if err != nil {
		log.Fatal(err, 3)
	}
	// 一条连接在数据库侧是常驻资源，而多个服务共享同一个实例的连接配额；
	// 单进程上限过大时，少数服务就能占满整个实例，其余服务连不上。
	// 容量按服务独立配置（DB_MAX_OPEN_CONNS / DB_MAX_IDLE_CONNS），缺省值保守。
	// 空闲连接限时回收、长连接定期重建：既释放用不上的额度，也避免服务端单方面
	// 断开后本地仍持有失效连接（MySQL 默认 8 小时 wait_timeout 即属此类）。
	maxIdle := setting.DB.MAXIDLECONNS
	if maxIdle <= 0 {
		maxIdle = 5
	}
	maxOpen := setting.DB.MAXOPENCONNS
	if maxOpen <= 0 {
		maxOpen = 25
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	errCH := OpenClickHouse()
	if errCH != nil {
		log.Error(errCH)
	}
}

func CreateTable(dst ...interface{}) {
	if setting.DB.PRE != "" && setting.DB.AUTOMIGRATE {
		createTable()
		dst = append(dst)
		if err := normalizePostgresCharTypes(dst...); err != nil {
			log.Fatal(err)
		}
		if err := alignPostgresExistingColumns(dst...); err != nil {
			log.Fatal(err)
		}
		migrationDB, err := SchemaMigrationDB(DB)
		if err != nil {
			log.Fatal(err)
		}
		err = migrationDB.AutoMigrate(dst...)
		if err != nil {
			log.Fatal(err)
		}
		log.Info("数据库表已生成")
	}
}

func createTable() {
	if setting.DB.PRE != "" && setting.DB.AUTOMIGRATE {
		models := []interface{}{&Files{}, &FilesTemp{}, &Settings{}, &Tables{}, &Fields{}}
		if err := normalizePostgresCharTypes(models...); err != nil {
			log.Fatal(err)
		}
		if err := alignPostgresExistingColumns(models...); err != nil {
			log.Fatal(err)
		}
		migrationDB, err := SchemaMigrationDB(DB)
		if err != nil {
			log.Fatal(err)
		}
		err = migrationDB.AutoMigrate(models...)
		if err != nil {
			log.Fatal(err)
		}
		log.Info("数据库表已生成")
	}
}

// normalizePostgresCharTypes 在 PostgreSQL 上迁移前，把模型声明的 char(n) 换成同义的 bpchar(n)。
//
// PostgreSQL 把 char(n) 列的类型名报告为 bpchar，而 gorm 的 postgres 迁移器按类型名前缀比较、
// 同义词表里又没有 bpchar，于是每次启动都判定类型不一致，对这类列执行
// ALTER COLUMN TYPE：持有整表排他锁并重建该列上的全部索引（线上 lms_files 每次锁 7~8 秒，
// 期间所有读写排队）。换成 bpchar(n) 后类型本身不变，只是让比较认出二者相同；
// 新建表时 bpchar(n) 与 char(n) 也是同一类型。模型源码继续写 char(n)，MySQL 等方言不受影响。
//
// 改写的是 gorm 缓存中的已解析 schema，AutoMigrate 用同一份缓存，因此必须在它之前调用；
// DataType 只参与 DDL 生成，不影响增删改查。
func normalizePostgresCharTypes(models ...interface{}) error {
	if DB == nil || DB.Dialector.Name() != "postgres" {
		return nil
	}
	for _, m := range models {
		stmt := &gorm.Statement{DB: DB}
		if err := stmt.Parse(m); err != nil {
			return err
		}
		for _, field := range stmt.Schema.Fields {
			declared := strings.ToLower(strings.TrimSpace(string(field.DataType)))
			for _, prefix := range []string{"char(", "character("} {
				if strings.HasPrefix(declared, prefix) {
					field.DataType = schema.DataType("bpchar" + declared[len(prefix)-1:])
					break
				}
			}
		}
	}
	return nil
}

// alignPostgresExistingColumns 消除 gorm 对已存在列的两类误判，避免每次启动都 ALTER 同一批列。
//
// gorm 比较已存在的列时，只要注释或默认值「看起来」不同就判定要改列，而 postgres 迁移器改列时
// 一律发 ALTER COLUMN TYPE / SET DEFAULT，持整表排他锁。下面两类差异改了也不会收敛，
// 于是每次进程启动都重来一遍（2026-10 线上 agent 每次启动对 8 张表发 19 条）：
//   - 注释：列注释由迁移脚本写入、模型标签没写时，gorm 判定不同而改列，但改列时并不同步注释
//     （模型注释为空就不发 COMMENT ON），下次照旧不同；
//   - 非字符串类型的默认值：jsonb 库里读回的是去掉引号与类型转换的 {}，模型标签写的是 '{}'；
//     数值库里读回 1，模型写 1.0。gorm 对这类字段逐字比较，永远不等。
//
// 处理只针对已存在的列，只改 gorm 缓存的已解析 schema（与 AutoMigrate 共用），不改任何库表；
// 新建表、新增列仍按模型标签生成 DDL。模型显式声明了不同的注释或默认值时不干预，照常迁移。
func alignPostgresExistingColumns(models ...interface{}) error {
	if DB == nil || DB.Dialector.Name() != "postgres" {
		return nil
	}
	migrator := DB.Migrator()
	for _, m := range models {
		if !migrator.HasTable(m) {
			continue
		}
		stmt := &gorm.Statement{DB: DB}
		if err := stmt.Parse(m); err != nil {
			return err
		}
		columnTypes, err := migrator.ColumnTypes(m)
		if err != nil {
			return err
		}
		columns := make(map[string]gorm.ColumnType, len(columnTypes))
		for _, ct := range columnTypes {
			columns[ct.Name()] = ct
		}
		for _, field := range stmt.Schema.Fields {
			if ct, ok := columns[field.DBName]; ok && field.DBName != "" {
				alignFieldWithExistingColumn(field, ct)
			}
		}
	}
	return nil
}

// alignFieldWithExistingColumn 对单个已存在列做对齐，规则见 alignPostgresExistingColumns。
func alignFieldWithExistingColumn(field *schema.Field, column gorm.ColumnType) {
	if field.PrimaryKey {
		return
	}
	if field.Comment == "" {
		if comment, ok := column.Comment(); ok && comment != "" {
			field.Comment = comment
		}
	}
	switch field.GORMDataType {
	case schema.String, schema.Time, schema.Bool:
		// gorm 对这几类已有专门的等价比较，不需要也不应干预。
		return
	}
	if !field.HasDefaultValue {
		return
	}
	dv, ok := column.DefaultValue()
	if !ok || dv == field.DefaultValue {
		return
	}
	declared := strings.Trim(field.DefaultValue, "'\"")
	if dv == declared {
		field.DefaultValue = dv
		return
	}
	// 数值默认值按值比较：库里读回 1，模型写 1.0，二者相等。
	if equalPostgresNumericDefaults(dv, declared) {
		field.DefaultValue = dv
	}
}

func CloseDB() {
	err = sqlDB.Close()
	if err != nil {
		log.Error("数据库连接关闭出错了！")
	}
}

type SqlErrType int

const (
	ErrNil            SqlErrType = 0
	ErrSql            SqlErrType = 1
	ErrRecordNotFound SqlErrType = 2
	ErrExist          SqlErrType = 3
)

func failed(err error) bool {
	return failedType(err) > ErrNil
}

func failedType(err error) SqlErrType {
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNil
		} else if fun.Stripos(err.Error(), "UNIQUE constraint failed") > -1 || fun.Stripos(err.Error(), "Error 1062: Duplicate entry") > -1 {
			return ErrExist
		}
		log.ErrorLev(4, err)
		return ErrSql
	} else {
		return ErrNil
	}
}
