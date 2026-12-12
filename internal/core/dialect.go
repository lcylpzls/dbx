package core

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/lcylpzls/errx"
)

// SQLType 是跨方言生成 SQL 时使用的逻辑类型。
type SQLType string

const (
	// SQLUUID 表示 UUID 类型。
	SQLUUID SQLType = "uuid"
	// SQLBigInt 表示 64 位整数类型。
	SQLBigInt SQLType = "bigint"
	// SQLBoolean 表示布尔类型。
	SQLBoolean SQLType = "boolean"
	// SQLJSON 表示 JSON 类型。
	SQLJSON SQLType = "json"
	// SQLBinary 表示二进制类型。
	SQLBinary SQLType = "binary"
	// SQLText 表示文本类型。
	SQLText SQLType = "text"
	// SQLTimestamp 表示 UTC Unix 毫秒时间戳类型。
	SQLTimestamp SQLType = "timestamp"
)

// Dialect 定义方言层的最小能力,只覆盖无法用同一份 SQL 表达的最小差异。
type Dialect interface {
	// Name 返回方言名,如 "mysql" / "sqlite" / "postgres"。
	Name() string
	// Placeholder 返回第 index 个参数占位符(index 从 0 开始)。
	Placeholder(index int) string
	// QuoteIdent 白名单校验标识符并加引号,非法输入返回 DBX_BAD_ARGUMENT。
	QuoteIdent(name string) (string, error)
	// LimitOffset 生成分页片段并返回追加参数;
	// start 是分页参数在全部参数中的起始序号(供 PostgreSQL 计算 $n)。
	LimitOffset(start int, limit, offset int64) (string, []any)
	// TypeName 返回逻辑 SQL 类型在方言中的列类型名。
	TypeName(kind SQLType) (string, error)
	// BooleanLiteral 返回布尔值对应的 SQL 字面量。
	BooleanLiteral(value bool) string
	// SupportsReturning 报告方言是否支持 RETURNING。
	SupportsReturning() bool
	// SupportsForUpdate 报告方言是否支持 FOR UPDATE。
	SupportsForUpdate() bool
	// UpsertClause 返回 UPSERT 前缀；target 为非空简单标识符。
	UpsertClause(target string) (string, error)
}

// TypeName 返回逻辑 SQL 类型在指定方言中的列类型名。
// d 为 nil 或类型不受支持时返回 DBX_BAD_ARGUMENT。
func TypeName(d Dialect, kind SQLType) (string, error) {
	if d == nil {
		return "", errx.NewCode(CodeBadArgument, "方言不能为空")
	}
	return d.TypeName(kind)
}

// identPattern 是标识符白名单:字母/下划线开头,仅含字母、数字、下划线与点。
var identPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// simpleIdentPattern 是 UPSERT 冲突目标白名单，只允许单列标识符。
var simpleIdentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// quoteIdent 白名单校验标识符,并按指定引号包裹各段。
func quoteIdent(name string, quote byte) (string, error) {
	if !identPattern.MatchString(name) {
		return "", errx.NewCodef(CodeBadArgument, "非法标识符 %q", name)
	}
	parts := strings.Split(name, ".")
	for i, part := range parts {
		parts[i] = string(quote) + part + string(quote)
	}
	return strings.Join(parts, "."), nil
}

var (
	mysqlTypeNames = map[SQLType]string{
		SQLUUID:      "char(36)",
		SQLBigInt:    "bigint",
		SQLBoolean:   "tinyint(1)",
		SQLJSON:      "json",
		SQLBinary:    "longblob",
		SQLText:      "longtext",
		SQLTimestamp: "bigint",
	}
	sqliteTypeNames = map[SQLType]string{
		SQLUUID:      "text",
		SQLBigInt:    "integer",
		SQLBoolean:   "integer",
		SQLJSON:      "text",
		SQLBinary:    "blob",
		SQLText:      "text",
		SQLTimestamp: "integer",
	}
	pgTypeNames = map[SQLType]string{
		SQLUUID:      "uuid",
		SQLBigInt:    "bigint",
		SQLBoolean:   "boolean",
		SQLJSON:      "jsonb",
		SQLBinary:    "bytea",
		SQLText:      "text",
		SQLTimestamp: "bigint",
	}
)

// typeName 从只读方言映射中返回类型名。
func typeName(names map[SQLType]string, kind SQLType) (string, error) {
	name, ok := names[kind]
	if !ok {
		return "", errx.NewCodef(CodeBadArgument, "不支持的 SQL 类型 %q", kind)
	}
	return name, nil
}

// validateUpsertTarget 校验 UPSERT 冲突目标。
func validateUpsertTarget(target string) error {
	if !simpleIdentPattern.MatchString(target) {
		return errx.NewCodef(CodeBadArgument, "UPSERT 冲突目标必须是非空简单标识符 %q", target)
	}
	return nil
}

// mysqlDialect 是 MySQL 方言。
type mysqlDialect struct{}

func (mysqlDialect) Name() string {
	return "mysql"
}

func (mysqlDialect) Placeholder(index int) string {
	return "?"
}

func (mysqlDialect) QuoteIdent(name string) (string, error) {
	return quoteIdent(name, '`')
}

func (mysqlDialect) LimitOffset(start int, limit, offset int64) (string, []any) {
	return "LIMIT ? OFFSET ?", []any{limit, offset}
}

func (mysqlDialect) TypeName(kind SQLType) (string, error) {
	return typeName(mysqlTypeNames, kind)
}

func (mysqlDialect) BooleanLiteral(value bool) string {
	return booleanLiteral(value)
}

func (mysqlDialect) SupportsReturning() bool {
	return false
}

func (mysqlDialect) SupportsForUpdate() bool {
	return true
}

func (mysqlDialect) UpsertClause(target string) (string, error) {
	if err := validateUpsertTarget(target); err != nil {
		return "", err
	}
	return "ON DUPLICATE KEY UPDATE", nil
}

// sqliteDialect 是 SQLite 方言。
type sqliteDialect struct{}

func (sqliteDialect) Name() string {
	return "sqlite"
}

func (sqliteDialect) Placeholder(index int) string {
	return "?"
}

func (sqliteDialect) QuoteIdent(name string) (string, error) {
	return quoteIdent(name, '"')
}

func (sqliteDialect) LimitOffset(start int, limit, offset int64) (string, []any) {
	return "LIMIT ? OFFSET ?", []any{limit, offset}
}

func (sqliteDialect) TypeName(kind SQLType) (string, error) {
	return typeName(sqliteTypeNames, kind)
}

func (sqliteDialect) BooleanLiteral(value bool) string {
	return booleanLiteral(value)
}

func (sqliteDialect) SupportsReturning() bool {
	return true
}

func (sqliteDialect) SupportsForUpdate() bool {
	return false
}

func (sqliteDialect) UpsertClause(target string) (string, error) {
	if err := validateUpsertTarget(target); err != nil {
		return "", err
	}
	return fmt.Sprintf(`ON CONFLICT ("%s") DO UPDATE SET`, target), nil
}

// pgDialect 是 PostgreSQL 方言。
type pgDialect struct{}

func (pgDialect) Name() string {
	return "postgres"
}

func (pgDialect) Placeholder(index int) string {
	return fmt.Sprintf("$%d", index+1)
}

func (pgDialect) QuoteIdent(name string) (string, error) {
	return quoteIdent(name, '"')
}

func (pgDialect) LimitOffset(start int, limit, offset int64) (string, []any) {
	return fmt.Sprintf("LIMIT $%d OFFSET $%d", start+1, start+2), []any{limit, offset}
}

func (pgDialect) TypeName(kind SQLType) (string, error) {
	return typeName(pgTypeNames, kind)
}

func (pgDialect) BooleanLiteral(value bool) string {
	return booleanLiteral(value)
}

func (pgDialect) SupportsReturning() bool {
	return true
}

func (pgDialect) SupportsForUpdate() bool {
	return true
}

func (pgDialect) UpsertClause(target string) (string, error) {
	if err := validateUpsertTarget(target); err != nil {
		return "", err
	}
	return fmt.Sprintf(`ON CONFLICT ("%s") DO UPDATE SET`, target), nil
}

// genericDialect 是未注册方言/测试驱动使用的回退方言,行为与 MySQL 一致。
type genericDialect struct{}

func (genericDialect) Name() string {
	return "generic"
}

func (genericDialect) Placeholder(index int) string {
	return "?"
}

func (genericDialect) QuoteIdent(name string) (string, error) {
	return quoteIdent(name, '`')
}

func (genericDialect) LimitOffset(start int, limit, offset int64) (string, []any) {
	return "LIMIT ? OFFSET ?", []any{limit, offset}
}

func (genericDialect) TypeName(kind SQLType) (string, error) {
	return typeName(mysqlTypeNames, kind)
}

func (genericDialect) BooleanLiteral(value bool) string {
	return booleanLiteral(value)
}

func (genericDialect) SupportsReturning() bool {
	return false
}

func (genericDialect) SupportsForUpdate() bool {
	return true
}

func (genericDialect) UpsertClause(target string) (string, error) {
	if err := validateUpsertTarget(target); err != nil {
		return "", err
	}
	return "ON DUPLICATE KEY UPDATE", nil
}

// booleanLiteral 返回各内置方言均支持的布尔字面量。
func booleanLiteral(value bool) string {
	if value {
		return "TRUE"
	}
	return "FALSE"
}

// dialects 是方言注册表,方言子包在 init 中注册。
var dialects = map[string]Dialect{}

func init() {
	RegisterDialect("mysql", mysqlDialect{})
	RegisterDialect("sqlite", sqliteDialect{})
	RegisterDialect("postgres", pgDialect{})
}

// RegisterDialect 注册方言,供 mysql / sqlite / pg 子包在 init 中调用。
func RegisterDialect(name string, d Dialect) {
	dialects[name] = d
}

// dialectFor 返回指定名称的方言,未注册时回退 genericDialect。
func dialectFor(name string) Dialect {
	if d, ok := dialects[name]; ok {
		return d
	}
	return genericDialect{}
}
