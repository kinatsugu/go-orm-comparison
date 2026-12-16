// Package storetest は、4つの実装に同じテストとベンチマークを当てます。
package storetest

import (
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kinatsugu/go-orm-comparison/internal/bunstore"
	"github.com/kinatsugu/go-orm-comparison/internal/dbtest"
	"github.com/kinatsugu/go-orm-comparison/internal/entstore"
	"github.com/kinatsugu/go-orm-comparison/internal/gormstore"
	"github.com/kinatsugu/go-orm-comparison/internal/model"
	"github.com/kinatsugu/go-orm-comparison/internal/sqlcstore"
)

// impl は、比べる実装1つ分の情報です。
type impl struct {
	name string
	new  func(tb testing.TB, db *sql.DB) model.Store
	// listQueries は、ListRecentPosts が送るSQLの数です。テストで実際の数と照らし合わせます。
	listQueries int64
	// mode は pgx がSQLを送る方式です。0 なら pgx の初期設定です。
	mode pgx.QueryExecMode
}

var impls = []impl{
	{"sqlc", func(_ testing.TB, db *sql.DB) model.Store { return sqlcstore.New(db) }, 2, 0},
	{"gorm", newGorm, 4, 0},
	{"ent", func(_ testing.TB, db *sql.DB) model.Store { return entstore.New(db) }, 3, 0},
	// Bun は値をSQLの文字列に埋め込むので、pgx のステートメントキャッシュと相性が悪いです。
	// そこで Bun だけ、キャッシュを使わない SimpleProtocol で送ります。
	{"bun", newBun, 2, pgx.QueryExecModeSimpleProtocol},
}

// bunDefaultMode は、Bun を pgx の初期設定のまま動かした場合です。ベンチマークでだけ使います。
var bunDefaultMode = impl{"bun-default-pgx", newBun, 2, 0}

func newBun(_ testing.TB, db *sql.DB) model.Store { return bunstore.New(db) }

func newGorm(tb testing.TB, db *sql.DB) model.Store {
	s, err := gormstore.New(db)
	if err != nil {
		tb.Fatal(err)
	}
	return s
}

// setup は、スキーマを作り直したDBと、その上に作った実装を返します。
func setup(tb testing.TB, im impl) (model.Store, *sql.DB, *dbtest.QueryCounter) {
	tb.Helper()
	db, counter := dbtest.OpenWithMode(tb, im.mode)
	return im.new(tb, db), db, counter
}
