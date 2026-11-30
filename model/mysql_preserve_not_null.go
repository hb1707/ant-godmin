package model

import (
	"fmt"
	"strings"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

type mysqlPreservingDialector struct{ *mysql.Dialector }

func newMySQLDialector(config mysql.Config) gorm.Dialector {
	return mysqlPreservingDialector{mysql.New(config).(*mysql.Dialector)}
}
func (d mysqlPreservingDialector) Migrator(db *gorm.DB) gorm.Migrator {
	upstream := d.Dialector.Migrator(db).(mysql.Migrator)
	upstream.Migrator.Config.Dialector = d
	return mysqlPreservingMigrator{Migrator: upstream}
}

type mysqlPreservingMigrator struct{ mysql.Migrator }

func (m mysqlPreservingMigrator) MigrateColumn(value interface{}, field *schema.Field, column gorm.ColumnType) error {
	if _, ok := field.TagSettings["PRESERVEEXISTINGNOTNULL"]; ok && !field.NotNull {
		nullable, known := column.Nullable()
		if !known {
			return fmt.Errorf("cannot determine existing nullability for %s", field.DBName)
		}
		if !nullable {
			copyField := *field
			copyField.NotNull = true
			return m.Migrator.Migrator.MigrateColumn(value, &copyField, column)
		}
	}
	return m.Migrator.Migrator.MigrateColumn(value, field, column)
}
func (m mysqlPreservingMigrator) AlterColumn(value interface{}, name string) error {
	return m.RunWithValue(value, func(stmt *gorm.Statement) error {
		if stmt.Schema == nil {
			return fmt.Errorf("cannot determine schema for %s", name)
		}
		field := stmt.Schema.LookUpField(name)
		if field == nil {
			return fmt.Errorf("failed to look up field with name: %s", name)
		}
		if _, marked := field.TagSettings["PRESERVEEXISTINGNOTNULL"]; !marked {
			return m.Migrator.AlterColumn(value, name)
		}
		target := *field
		if _, ok := field.TagSettings["PRESERVEEXISTINGNOTNULL"]; ok && !field.NotNull {
			cols, err := m.Migrator.ColumnTypes(value)
			if err != nil {
				return err
			}
			found := false
			for _, col := range cols {
				if col.Name() == field.DBName {
					nullable, known := col.Nullable()
					if !known {
						return fmt.Errorf("cannot determine existing nullability for %s", name)
					}
					target.NotNull = !nullable
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("cannot find existing column %s", name)
			}
		}
		full := m.Migrator.FullDataTypeOf(&target)
		if m.Dialector.DontSupportRenameColumnUnique {
			full.SQL = strings.Replace(full.SQL, " UNIQUE ", " ", 1)
		}
		return m.DB.Exec("ALTER TABLE ? MODIFY COLUMN ? ?", m.CurrentTable(stmt), clause.Column{Name: field.DBName}, full).Error
	})
}
