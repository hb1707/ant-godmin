# 现有非空约束的迁移保护

`preserveExistingNotNull` 仅用于经业务审阅、模型允许可空但已有数据库可能设置非空约束的字段。框架 `model.CreateTable` 在 MySQL/MariaDB 上使用独立迁移会话保留已有非空约束，新建字段按可空模型创建。PostgreSQL 原有迁移器直接识别该标记。业务数据库连接保持原生 MySQL 方言。

外部代码手动迁移这些字段时，必须使用 `model.SchemaMigrationDB(db)` 取得会话并检查错误，再在返回的会话上调用 `AutoMigrate` 或 `Migrator()`。直接调用原始 MySQL `db.AutoMigrate` 或原始 `db.Migrator().AlterColumn` 会绕过该保护，可能放宽已有约束；不能将手动迁移的调用方视为已保护。非原生 MySQL 方言包装会返回错误，不能降级为不受保护的迁移。实际部署前应清点迁移入口和数据库约束。

该标记不校验业务数据或外部写入方，不替代数据库契约审阅及按环境验收。
