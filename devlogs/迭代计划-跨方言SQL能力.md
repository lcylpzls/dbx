# dbx v1.3.0 迭代计划：跨方言 SQL 类型与片段

> 关联 Issue：[#5 feat: 增加跨方言 SQL 类型映射与 SQL 片段能力](https://github.com/lcylpzls/dbx/issues/5)
>
> 基线：`v1.2.0`（Go 1.26.12）
>
> 状态：已完成（2026-12-12）

## 1. 可行性结论

本 Issue 可以处理，且不需要新增依赖。

本迭代面向下游“生成 SQL 语句”的兼容性，不负责扩展 `One` / `List` 的扫描类型。

当前方言层已经负责占位符、标识符引用和分页，适合继续承载有限的跨方言能力：

- 新增逻辑 SQL 类型，并由 PostgreSQL、SQLite、MySQL 方言返回对应 SQL 类型；
- 新增布尔字面量、UPSERT 前缀及 `RETURNING` / `FOR UPDATE` 能力标志；
- 继续复用现有 `CodeBadArgument` 错误码与构造器安全边界；
- 保持静态迁移文件模式，不在运行时生成完整 DDL。

本迭代会把公开 `Dialect` 从 4 个方法扩展到 9 个方法。该行为属于破坏性接口变更，但符合家族规则：模块路径不增加 `/vN`，在 `v1.*.*` 内直接演进，不承诺向后兼容。

上线前基线已核对：

```powershell
$env:GOTOOLCHAIN='go1.26.12'
go test -count=1 -cover ./...
go vet ./...
```

结果：全部包测试通过，语句覆盖率均为 100%，`go vet` 无告警。

### 1.1 “100% 覆盖”口径

三种数据库不存在一一对应、封闭且稳定的完整原生类型集合，因此不能承诺“所有
PostgreSQL / MySQL / SQLite 原生类型都可以通过一个 SQLType 无损互转”。

面向 SQL 生成时，本迭代的 100% 覆盖定义为：

1. 每个公开 `SQLType` 都有 PostgreSQL、SQLite、MySQL 和 generic 的确定结果；
2. 每个公开 SQL 片段能力都有三方言实现和能力标志；
3. 未能跨方言表达的类型、子句和参数化 DDL 场景必须返回稳定错误或明确留给静态迁移 SQL；
4. 下游只使用 `dbx` 公共 API 表达类型和片段意图，不在业务 Repository 中按数据库名称分支；
5. 参数化类型（如 `decimal(p,s)`、`varchar(n)`）继续由静态迁移 SQL 明确定义，不由无参数 `TypeName` 猜测。

## 2. 本次范围

### 2.1 新增逻辑 SQL 类型

在 `internal/core` 定义并通过根包导出：

```go
type SQLType string

const (
	SQLUUID      SQLType = "uuid"
	SQLBigInt    SQLType = "bigint"
	SQLBoolean   SQLType = "boolean"
	SQLJSON      SQLType = "json"
	SQLBinary    SQLType = "binary"
	SQLText      SQLType = "text"
	SQLTimestamp SQLType = "timestamp"
)
```

根包通过类型别名和常量别名导出，不重复定义。

### 2.2 扩展 Dialect

最终接口：

```go
type Dialect interface {
	Name() string
	Placeholder(index int) string
	QuoteIdent(name string) (string, error)
	LimitOffset(start int, limit, offset int64) (string, []any)
	TypeName(kind SQLType) (string, error)
	BooleanLiteral(value bool) string
	SupportsReturning() bool
	SupportsForUpdate() bool
	UpsertClause(target string) (string, error)
}
```

根包新增便捷入口和方言访问器：

```go
func TypeName(d Dialect, kind SQLType) (string, error)
func (db *DB) Dialect() Dialect
```

调用方式：

```go
name, err := dbx.TypeName(db.Dialect(), dbx.SQLUUID)
```

`DB.Dialect` 只返回当前已选中的方言；不参与连接生命周期管理，也不需要由调用方关闭。

### 2.3 类型映射

| 逻辑类型 | Go 推荐表示 | PostgreSQL | SQLite | MySQL | generic |
| --- | --- | --- | --- | --- | --- |
| `SQLUUID` | `string` | `uuid` | `text` | `char(36)` | `char(36)` |
| `SQLBigInt` | `int64` | `bigint` | `integer` | `bigint` | `bigint` |
| `SQLBoolean` | `bool` | `boolean` | `integer` | `tinyint(1)` | `tinyint(1)` |
| `SQLJSON` | `json.RawMessage` | `jsonb` | `text` | `json` | `json` |
| `SQLBinary` | `[]byte` | `bytea` | `blob` | `longblob` | `longblob` |
| `SQLText` | `string` | `text` | `text` | `longtext` | `longtext` |
| `SQLTimestamp` | `int64` | `bigint` | `integer` | `bigint` | `bigint` |

`generic` 是未注册驱动使用的兼容方言，继续沿用 MySQL 风格能力。

`SQLTimestamp` 表示 UTC Unix 毫秒，不表示数据库原生日期时间类型。转换、时区和精度由调用方在上层统一处理。

Go 推荐表示用于文档、示例和测试基线，不扩展本 Issue 的扫描契约。

### 2.4 Go 参数值契约

SQL 生成只决定类型名和固定片段；动态值一律作为绑定参数交给 `database/sql`，不转换成 SQL 字面量。

下游推荐使用以下可移植参数类型：

| Go 类型 | 用途 |
| --- | --- |
| `nil` | `NULL` |
| `bool` | 布尔参数 |
| `int64` | 整数、UTC Unix 毫秒时间 |
| `float64` | 浮点参数 |
| `string` | 文本、UUID、十进制文本、JSON 文本 |
| `[]byte` / `json.RawMessage` | 二进制、原始 JSON |
| `time.Time` | 原生日期时间参数 |
| `sql.NamedArg` | 命名参数；由调用方确保目标数据库支持 |

映射关系如下：

- 业务值必须有明确逻辑类型，推荐使用上表值类型；
- 映射到其他整数宽度或浮点宽度由调用方在绑定前完成，并自行检查范围；
- `decimal` 使用字符串或调用方自定义类型，禁止隐式转为 `float64`；
- `SQLTimestamp` 使用 `int64` UTC Unix 毫秒，不依赖本地时区；
- 指针、业务结构体、数组、映射、切片和自定义类型不自动序列化为 SQL；
- `dbx` 不负责为任意 Go 类型推导 SQLType，也不负责跨驱动值扫描标准化。

### 2.5 三种数据库原生类型边界

#### MySQL 8.4

| 类型族 | MySQL 类型 | `dbx` 处理 |
| --- | --- | --- |
| 布尔与整数 | `BOOLEAN` / `BOOL` / `TINYINT` / `SMALLINT` / `MEDIUMINT` / `INT` / `BIGINT` / `SERIAL` | `SQLBoolean` 或按具体宽度直接 SQL；Go 使用 `bool` / 有符号整数 |
| 无符号整数 | `TINYINT UNSIGNED` 至 `BIGINT UNSIGNED` | MySQL 专有；Go 使用对应 `uint` 宽度或 `uint64` |
| 定点与浮点 | `DECIMAL` / `NUMERIC` / `FLOAT` / `DOUBLE` | 参数化或精度敏感类型使用静态 SQL；`decimal` 使用字符串或自定义绑定类型 |
| 位类型 | `BIT` | 原生专有；按 `[]byte` 或 `uint64` 自定义处理 |
| 日期与时间点 | `DATE` / `DATETIME` / `TIMESTAMP` | `time.Time`；统一毫秒时间仍用 `SQLTimestamp` |
| 时间量与年份 | `TIME` / `YEAR` | `TIME` 使用字符串或自定义绑定类型；`YEAR` 使用整数；均不伪造跨库类型 |
| 字符与文本 | `CHAR` / `VARCHAR` / `TINYTEXT` / `TEXT` / `MEDIUMTEXT` / `LONGTEXT` | `SQLText` 只表示基础长文本；长度和字符集由静态 DDL 决定 |
| 二进制与 BLOB | `BINARY` / `VARBINARY` / `TINYBLOB` / `BLOB` / `MEDIUMBLOB` / `LONGBLOB` | `SQLBinary` 对应 `LONGBLOB`；其他宽度直接 SQL |
| 枚举与集合 | `ENUM` / `SET` | 原生专有，不进入跨库 SQLType |
| JSON | `JSON` | `SQLJSON` |
| 空间类型 | `GEOMETRY` / `POINT` / `LINESTRING` / `POLYGON` / `MULTIPOINT` / `MULTILINESTRING` / `MULTIPOLYGON` / `GEOMETRYCOLLECTION` | 原生专有，不进入跨库 SQLType |

#### PostgreSQL 16

| 类型族 | PostgreSQL 类型 | `dbx` 处理 |
| --- | --- | --- |
| 布尔与整数 | `boolean` / `smallint` / `integer` / `bigint` / `serial` 系列 | `SQLBoolean` / `SQLBigInt`；其他宽度直接 SQL |
| 定点与浮点 | `numeric` / `decimal` / `real` / `double precision` / `money` | 精度敏感类型使用静态 SQL；`money` 不进入跨库 SQLType |
| 字符 | `char(n)` / `varchar(n)` / `text` | `SQLText`；长度版本使用静态 SQL |
| 二进制 | `bytea` | `SQLBinary` |
| 日期与时间点 | `date` / `timestamp` / `timestamptz` | `time.Time`；统一毫秒时间用 `SQLTimestamp` |
| 时间量与带时区时间 | `time` / `timetz` / `interval` | 使用字符串或自定义绑定类型，不强行映射为 `time.Time` |
| UUID | `uuid` | `SQLUUID`，Go 使用 `string` |
| JSON、JSONPath 与 XML | `json` / `jsonb` / `jsonpath` / `xml` | `SQLJSON`；`jsonpath` 与 `xml` 使用静态 SQL 和自定义映射 |
| 位串 | `bit(n)` / `bit varying(n)` | 原生专有，不进入跨库 SQLType |
| 网络 | `inet` / `cidr` / `macaddr` / `macaddr8` | PostgreSQL 专有，使用字符串和静态 SQL |
| 几何 | `point` / `line` / `lseg` / `box` / `path` / `polygon` / `circle` | PostgreSQL 专有 |
| 全文检索 | `tsvector` / `tsquery` | PostgreSQL 专有 |
| 复合与扩展类型 | 数组、复合类型、范围、域、枚举、OID / `reg*` 系列、`pg_lsn`、`txid_snapshot`、`pg_snapshot` | PostgreSQL 专有；不得伪造跨库 SQLType |
| 伪类型与内部类型 | `record` / `void` / `trigger` / `internal` / `anyelement` 等 | 不作为普通列映射；仅用于 PostgreSQL 函数和系统目录 |

#### SQLite 3.53.3

SQLite 只有五个存储类，列声明类型由类型亲和性解释：

| 存储类 | Go 表示 | `dbx` 处理 |
| --- | --- | --- |
| `NULL` | 指针 `nil` 或零值 | 统一 NULL 语义 |
| `INTEGER` | `int64`，兼容范围内可使用其他整数宽度 | `SQLBigInt`、`SQLBoolean`、`SQLTimestamp` 的底层存储 |
| `REAL` | `float64` | 浮点类型直接使用 `REAL` |
| `TEXT` | `string` | `SQLText`、`SQLUUID`、`SQLJSON`、日期时间文本 |
| `BLOB` | `[]byte` | `SQLBinary` |

SQLite 的五种类型亲和性为 `TEXT`、`NUMERIC`、`INTEGER`、`REAL`、`BLOB`。任意声明类型名都可能因包含 `INT`、`CHAR`、`CLOB`、`TEXT`、`BLOB`、`REAL`、`FLOA`、`DOUB` 或 `NUM` 等子串落入对应亲和性；因此真正可完整枚举的是五个存储类，而不是任意声明名称。

`BOOLEAN`、`DATE`、`DATETIME`、`JSON`、`UUID` 在非 STRICT SQLite 中都不是独立存储类；STRICT 表只接受 `INTEGER`、`REAL`、`TEXT`、`BLOB`、`ANY`。因此跨库类型映射协议必须依赖业务约定，不能依赖 SQLite 强制类型校验。

SQLite 日期时间也没有统一物理编码：ISO 文本可由 `time.Time` 扫描路径解析；Unix 秒或毫秒的 `INTEGER` / `REAL` 存储应按业务约定显式转换，禁止猜测单位与时区。

参数化长度、精度、时区、数组维度、集合约束和小数舍入不在无参数 `TypeName` 能力内。此类需求继续使用各数据库静态迁移 SQL，并通过 `driver.Valuer`、自定义参数类型或 `RowMapper` 显式处理。

## 3. SQL 片段契约

### 3.1 生成能力矩阵

| 能力 | API | PostgreSQL | SQLite | MySQL |
| --- | --- | --- | --- | --- |
| 方言名称 | `Name` | `postgres` | `sqlite` | `mysql` |
| 参数占位符 | `Placeholder` | `$n` | `?` | `?` |
| 标识符引用 | `QuoteIdent` | `"name"` | `"name"` | `` `name` `` |
| 分页片段 | `LimitOffset` | `LIMIT $n OFFSET $n+1` | `LIMIT ? OFFSET ?` | `LIMIT ? OFFSET ?` |
| 列类型 | `TypeName` | 公共逻辑类型映射 | 公共逻辑类型映射 | 公共逻辑类型映射 |
| 布尔字面量 | `BooleanLiteral` | `TRUE/FALSE` | `TRUE/FALSE` | `TRUE/FALSE` |
| RETURNING | `SupportsReturning` | 支持 | 支持 | 不支持 |
| FOR UPDATE | `SupportsForUpdate` | 支持 | 不支持 | 支持 |
| UPSERT 前缀 | `UpsertClause` | `ON CONFLICT ... DO UPDATE SET` | `ON CONFLICT ... DO UPDATE SET` | `ON DUPLICATE KEY UPDATE` |

除布尔字面量外，动态值必须作为绑定参数返回，不能由下游自行拼接进 SQL。

### 3.2 布尔字面量

所有内置方言统一返回：

```text
TRUE
FALSE
```

PostgreSQL、SQLite 和 MySQL 均支持上述关键字；返回固定关键字，不接受外部文本拼接。

### 3.3 能力标志

| 方言 | `SupportsReturning` | `SupportsForUpdate` |
| --- | --- | --- |
| PostgreSQL | `true` | `true` |
| SQLite | `true` | `false` |
| MySQL | `false` | `true` |
| generic | `false` | `true` |

当前 SQLite 驱动 `modernc.org/sqlite v1.56.0` 内置 SQLite 3.53.3，满足 `RETURNING` 所需版本。

能力标志只表达基础支持意图，不检查表引擎、隔离级别、MySQL 版本差异或业务事务上下文。

### 3.4 UPSERT 前缀

`UpsertClause(target)` 只返回不完整的 UPSERT 前缀，不生成完整业务语句。

```text
PostgreSQL: ON CONFLICT ("id") DO UPDATE SET
SQLite:     ON CONFLICT ("id") DO UPDATE SET
MySQL:      ON DUPLICATE KEY UPDATE
generic:    ON DUPLICATE KEY UPDATE
```

约束：

- `target` 必须是非空的单个简单标识符；
- 允许格式为 `[A-Za-z_][A-Za-z0-9_]*`；
- 不支持点号、逗号、表达式或复合冲突键；
- 所有方言都校验 `target`，即使 MySQL 不使用该参数，避免跨方言行为漂移；
- 返回结果不含末尾空格和分号，调用方追加一个空格及赋值部分；
- PostgreSQL / SQLite 的 `target` 必须经过方言标识符引用；
- MySQL 的 `ON DUPLICATE KEY UPDATE` 不使用冲突目标。

示例：

```go
prefix, err := db.Dialect().UpsertClause("id")
sqlText := prefix + " name = ?"
```

赋值两侧的列名、`excluded` / `VALUES()` 用法及参数占位符仍由调用方按目标方言书写，不在本迭代范围内自动改写。

## 4. 错误语义

不新增错误码，继续使用稳定的 `DBX_BAD_ARGUMENT`：

| 场景 | 结果 |
| --- | --- |
| `d == nil` 调用 `TypeName` | `DBX_BAD_ARGUMENT` |
| 未知 `SQLType` | `DBX_BAD_ARGUMENT` |
| `UpsertClause` 空目标 | `DBX_BAD_ARGUMENT` |
| `UpsertClause` 非法标识符 | `DBX_BAD_ARGUMENT` |

错误通过 `errx.NewCodef` / `errx.NewCode` 构造，调用方使用 `errx.Is(err, dbx.CodeBadArgument)` 判断，禁止匹配字符串。

## 5. 影响文件

| 文件 | 变更 |
| --- | --- |
| `internal/core/dialect.go` | 新增 `SQLType`、类型映射、布尔字面量、能力标志、UPSERT 前缀 |
| `internal/core/dbx.go` | 新增 `DB.Dialect()` |
| `internal/core/dialect_test.go` | 三方言映射、片段、标志、错误与契约测试 |
| `api.go` | 导出 `SQLType`、7 个常量、`TypeName` |
| `api_test.go` | 黑盒覆盖公开类型、常量、函数与 `DB.Dialect()` |
| `README.md` | 功能清单、方言能力表、调用示例 |
| `docs/architecture.md` | 更新方言层职责与能力边界 |
| `doc.go` | 包说明补充跨方言 SQL 类型能力 |
| `CHANGELOG.md` | 新增 `v1.3.0` 破坏性变更与能力说明 |
| `go.mod` / `go.sum` | Go 基线提升至 1.26.12，`x/text` 升级至 v0.41.0 |
| `.github/workflows/*.yml` | CI / Release 统一使用 Go 1.26.12 |
| `examples/*/go.mod` | 示例模块 Go 基线同步为 1.26.12 |
| `devlogs/迭代计划-跨方言SQL能力.md` | 本迭代文档 |

不修改 `go.mod`，不新增第三方依赖。

## 6. 实施步骤

### 步骤 1：类型与公开 API

- 在 `internal/core/dialect.go` 定义 `SQLType` 和 7 个常量；
- 在根包 `api.go` 添加类型别名与常量别名；
- 添加 `TypeName` 转发函数；
- 添加 `DB.Dialect()`。

### 步骤 2：扩展内置方言

- MySQL、SQLite、PostgreSQL、generic 全部实现新增 5 个方法；
- PostgreSQL / SQLite 复用现有标识符引用规则处理 UPSERT 目标；
- MySQL / generic 返回固定 UPSERT 前缀；
- 未知类型统一返回 `CodeBadArgument`。

### 步骤 3：补齐单元与契约测试

- 对 4 个方言和 7 种逻辑类型执行完整映射矩阵测试；
- 验证未知类型、nil 方言、空 UPSERT 目标和非法 UPSERT 目标；
- 验证 `TRUE` / `FALSE`、RETURNING、FOR UPDATE、UPSERT 前缀；
- 保留并扩展现有占位符、分页、标识符引用测试；
- 增加编译期接口断言和运行时方言能力表测试，确保所有内置方言实现同一接口；
- 增加生成能力矩阵测试：7 个 `SQLType` 与 8 项方言片段能力逐项覆盖；
- 测试只使用绑定参数，不生成 SQL 值字面量；
- 根包黑盒测试覆盖新增导出面。

### 步骤 4：文档与示例

- README 增加一行调用示例：

```go
name, err := dbx.TypeName(db.Dialect(), dbx.SQLUUID)
```

- README 增加类型映射与能力矩阵；
- 架构文档明确“固定片段由 dbx 提供，完整 SQL 和迁移文件仍由业务维护”；
- 文档明确 `SQLTimestamp` 的 UTC Unix 毫秒约定；
- 文档明确 UPSERT 只返回前缀，不自动生成赋值部分。
- 文档保留 MySQL、PostgreSQL、SQLite 原生类型边界表，禁止使用“100% 全库原生类型互转”的误导表述。

### 步骤 5：质量门禁与发布

- `gofmt` 全部修改文件；
- `go test -count=1 ./...`；
- `go test -count=1 -cover ./...`，保持全部包 100%；
- `go test -race -count=1 ./...`；
- `go vet ./...`；
- `staticcheck ./...`；
- 现有 3 个 fuzz 目标短跑；
- `govulncheck ./...`；
- 更新版本为 `v1.3.0`，提交、打 tag 和推送必须另行获得授权。

## 7. 验收清单

- [x] 根包可引用 `SQLType` 与 7 个逻辑类型常量；
- [x] `dbx.TypeName` 和 `db.Dialect().TypeName` 均可返回内置方言映射；
- [x] PostgreSQL、SQLite、MySQL 全部映射与本文表格一致；
- [x] 未知逻辑类型返回 `DBX_BAD_ARGUMENT`；
- [x] `BooleanLiteral` 返回 `TRUE` / `FALSE`；
- [x] 7 个 SQLType 均写明 Go 推荐表示和 NULL 行为；
- [x] 7 个 SQLType 与 8 项方言片段能力均有完整矩阵测试；
- [x] 所有动态值都通过绑定参数传递，不生成自定义 SQL 值字面量；
- [x] PostgreSQL / MySQL / SQLite 专有类型边界均已逐类说明；
- [x] RETURNING / FOR UPDATE 标志与能力表一致；
- [x] UPSERT 前缀合法，非法目标被拒绝且不存在 SQL 注入入口；
- [x] 自定义 `Dialect` 的破坏性迁移已写入 CHANGELOG；
- [x] README、架构文档和示例与实现一致；
- [x] 全部包覆盖率 100%，全部质量门禁通过。

## 8. 明确不做

- 不运行时生成完整 CREATE TABLE / ALTER TABLE；
- 不翻译 JOIN、子查询、窗口函数、JSON 操作符等完整 SQL；
- 不自动生成 PostgreSQL `excluded.*` 或 MySQL `VALUES(col)` 赋值；
- 不承诺 PostgreSQL 数组、范围、几何、网络类型与另外两种数据库互相映射；
- 不承诺 MySQL `ENUM`、`SET`、空间类型或 SQLite 动态类型得到统一物理类型；
- 不为 `decimal(p,s)`、`varchar(n)`、时区和数组维度自动推断参数；
- 不扩展 `One` / `List` 的 Go 扫描类型；
- 不把任意 Go 结构体、切片、映射序列化为 SQL；
- 不把 `driverName` 分支下沉成新的隐式行为；
- 不修改 `dbx/mysql`、`dbx/pg`、`dbx/sqlite` 子包结构；
- 不新增 MySQL 独立 CI job；现有 MySQL 服务容器作业继续有效；
- 不引入兼容层、旧接口适配器或第三方 SQL 构建器。

## 9. 风险与处置

| 风险 | 处置 |
| --- | --- |
| 扩展 `Dialect` 导致外部自定义实现编译失败 | 在 CHANGELOG 标注破坏性变更，随 `v1.3.0` 发布 |
| 把“公共类型 100%”误解为“三库全部原生类型可互转” | 文档区分公共 SQLType、Go 参数契约和原生专有边界 |
| 精度敏感类型被映射为浮点数 | decimal 使用字符串或自定义绑定类型，禁止隐式 float |
| 下游把 SQL 生成映射误当成扫描类型承诺 | 文档明确只负责 SQL 文本与绑定参数契约 |
| `SQLTimestamp` 被误当数据库原生时间类型 | 文案和 GoDoc 明确为 UTC Unix 毫秒整数 |
| SQLite JSON 仅使用 `text`，无结构校验 | 明确类型映射只负责列类型，不承担约束设计 |
| MySQL UUID 使用 `char(36)`，无二进制优化 | 保持跨方言可读性，后续按真实性能数据再决策 |
| UPSERT 只提供前缀，业务赋值仍需方言差异 | 在 API 文档明确边界，不伪装成完整 SQL 生成器 |
| `FOR UPDATE` 受表引擎和事务上下文影响 | 标志只表示语法能力，实际可用性由业务事务保证 |
| dbx 的 Go 安全基线高于家族统一基线 1.26.5 | 本模块使用 1.26.12；后续应推动全家族安全基线同步 |

## 10. 官方类型依据

- MySQL 8.4 Data Types：<https://dev.mysql.com/doc/refman/8.4/en/data-types.html>
- PostgreSQL 16 Data Types：<https://www.postgresql.org/docs/16/datatype.html>
- SQLite Datatypes In SQLite：<https://www.sqlite.org/datatype3.html>
- SQLite STRICT Tables：<https://www.sqlite.org/stricttables.html>
