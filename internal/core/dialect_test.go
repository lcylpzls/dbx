package core

import (
	"testing"

	"github.com/lcylpzls/errx"
	"github.com/lcylpzls/testx"
)

var (
	_ Dialect = mysqlDialect{}
	_ Dialect = sqliteDialect{}
	_ Dialect = pgDialect{}
	_ Dialect = genericDialect{}
)

func TestDialectName(t *testing.T) {
	cases := []struct {
		d    Dialect
		want string
	}{
		{mysqlDialect{}, "mysql"},
		{sqliteDialect{}, "sqlite"},
		{pgDialect{}, "postgres"},
		{genericDialect{}, "generic"},
	}
	for _, tc := range cases {
		testx.RequireEqual(t, tc.d.Name(), tc.want)
	}
}

func TestDialectPlaceholder(t *testing.T) {
	for _, d := range []Dialect{mysqlDialect{}, sqliteDialect{}, genericDialect{}} {
		testx.RequireEqual(t, d.Placeholder(0), "?")
		testx.RequireEqual(t, d.Placeholder(2), "?")
	}
	testx.RequireEqual(t, (pgDialect{}).Placeholder(0), "$1")
	testx.RequireEqual(t, (pgDialect{}).Placeholder(2), "$3")
}

func TestDialectQuoteIdent(t *testing.T) {
	cases := []struct {
		d    Dialect
		name string
		want string
	}{
		{mysqlDialect{}, "users", "`users`"},
		{mysqlDialect{}, "users.id", "`users`.`id`"},
		{sqliteDialect{}, "users", `"users"`},
		{pgDialect{}, "users.id", `"users"."id"`},
		{genericDialect{}, "users", "`users`"},
	}
	for _, tc := range cases {
		got, err := tc.d.QuoteIdent(tc.name)
		testx.RequireNoError(t, err)
		testx.RequireEqual(t, got, tc.want)
	}
	invalid := []string{"", "1abc", "a b", "a;b", "a-b"}
	for _, name := range invalid {
		for _, d := range []Dialect{mysqlDialect{}, pgDialect{}} {
			_, err := d.QuoteIdent(name)
			testx.RequireErrCode(t, err, CodeBadArgument)
		}
	}
}

func TestDialectLimitOffset(t *testing.T) {
	cases := []struct {
		d        Dialect
		wantSQL  string
		wantArgs []any
	}{
		{mysqlDialect{}, "LIMIT ? OFFSET ?", []any{int64(10), int64(20)}},
		{sqliteDialect{}, "LIMIT ? OFFSET ?", []any{int64(10), int64(20)}},
		{pgDialect{}, "LIMIT $4 OFFSET $5", []any{int64(10), int64(20)}},
		{genericDialect{}, "LIMIT ? OFFSET ?", []any{int64(10), int64(20)}},
	}
	for _, tc := range cases {
		sqlText, args := tc.d.LimitOffset(3, 10, 20)
		testx.RequireEqual(t, sqlText, tc.wantSQL)
		testx.RequireEqual(t, args, tc.wantArgs)
	}
}

func TestDialectFor(t *testing.T) {
	testx.RequireEqual(t, dialectFor("sqlite").Name(), "sqlite")
	testx.RequireEqual(t, dialectFor("dbxtest").Name(), "generic")
}

func TestRegisterDialect(t *testing.T) {
	RegisterDialect("test-dialect", mysqlDialect{})
	testx.RequireEqual(t, dialectFor("test-dialect").Name(), "mysql")
}

func TestDialectTypeName(t *testing.T) {
	cases := []struct {
		kind   SQLType
		mysql  string
		sqlite string
		pg     string
	}{
		{kind: SQLUUID, mysql: "char(36)", sqlite: "text", pg: "uuid"},
		{kind: SQLBigInt, mysql: "bigint", sqlite: "integer", pg: "bigint"},
		{kind: SQLBoolean, mysql: "tinyint(1)", sqlite: "integer", pg: "boolean"},
		{kind: SQLJSON, mysql: "json", sqlite: "text", pg: "jsonb"},
		{kind: SQLBinary, mysql: "longblob", sqlite: "blob", pg: "bytea"},
		{kind: SQLText, mysql: "longtext", sqlite: "text", pg: "text"},
		{kind: SQLTimestamp, mysql: "bigint", sqlite: "integer", pg: "bigint"},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			checks := []struct {
				d    Dialect
				want string
			}{
				{d: mysqlDialect{}, want: tc.mysql},
				{d: sqliteDialect{}, want: tc.sqlite},
				{d: pgDialect{}, want: tc.pg},
				{d: genericDialect{}, want: tc.mysql},
			}
			for _, check := range checks {
				got, err := check.d.TypeName(tc.kind)
				testx.RequireNoError(t, err)
				testx.RequireEqual(t, got, check.want)
			}
		})
	}
}

func TestDialectTypeNameUnknown(t *testing.T) {
	for _, d := range []Dialect{mysqlDialect{}, sqliteDialect{}, pgDialect{}, genericDialect{}} {
		_, err := d.TypeName(SQLType("unknown"))
		testx.RequireErrCode(t, err, CodeBadArgument)
	}
}

func TestTypeName(t *testing.T) {
	got, err := TypeName(pgDialect{}, SQLUUID)
	testx.RequireNoError(t, err)
	testx.RequireEqual(t, got, "uuid")

	_, err = TypeName(nil, SQLUUID)
	testx.RequireErrCode(t, err, CodeBadArgument)

	_, err = TypeName(pgDialect{}, SQLType("unknown"))
	testx.RequireErrCode(t, err, CodeBadArgument)
}

func TestDialectBooleanLiteral(t *testing.T) {
	for _, d := range []Dialect{mysqlDialect{}, sqliteDialect{}, pgDialect{}, genericDialect{}} {
		testx.RequireEqual(t, d.BooleanLiteral(true), "TRUE")
		testx.RequireEqual(t, d.BooleanLiteral(false), "FALSE")
	}
}

func TestDialectCapabilities(t *testing.T) {
	cases := []struct {
		name      string
		d         Dialect
		returning bool
		forUpdate bool
	}{
		{name: "mysql", d: mysqlDialect{}, returning: false, forUpdate: true},
		{name: "sqlite", d: sqliteDialect{}, returning: true, forUpdate: false},
		{name: "postgres", d: pgDialect{}, returning: true, forUpdate: true},
		{name: "generic", d: genericDialect{}, returning: false, forUpdate: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testx.RequireEqual(t, tc.d.SupportsReturning(), tc.returning)
			testx.RequireEqual(t, tc.d.SupportsForUpdate(), tc.forUpdate)
		})
	}
}

func TestDialectUpsertClause(t *testing.T) {
	cases := []struct {
		name string
		d    Dialect
		want string
	}{
		{name: "mysql", d: mysqlDialect{}, want: "ON DUPLICATE KEY UPDATE"},
		{name: "sqlite", d: sqliteDialect{}, want: `ON CONFLICT ("id") DO UPDATE SET`},
		{name: "postgres", d: pgDialect{}, want: `ON CONFLICT ("id") DO UPDATE SET`},
		{name: "generic", d: genericDialect{}, want: "ON DUPLICATE KEY UPDATE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.d.UpsertClause("id")
			testx.RequireNoError(t, err)
			testx.RequireEqual(t, got, tc.want)
		})
	}
}

func TestDialectUpsertClauseInvalidTarget(t *testing.T) {
	for _, target := range []string{"", "1id", "users.id", "id,name", "id;DROP TABLE users"} {
		for _, d := range []Dialect{mysqlDialect{}, sqliteDialect{}, pgDialect{}, genericDialect{}} {
			_, err := d.UpsertClause(target)
			if !errx.Is(err, CodeBadArgument) {
				t.Errorf("%s UPSERT 目标 %q 错误码不符：%v", d.Name(), target, err)
			}
		}
	}
}
