// Package dbtest は、テストとベンチマークで使うDB接続を用意します。
//
// どのライブラリにも同じ *sql.DB（中身は pgx ドライバ）を渡します。
// ドライバをそろえることで、差が出たときに「ライブラリの違い」だと言えるようにしています。
package dbtest

import (
	"context"
	"database/sql"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/kinatsugu/go-orm-comparison/db"
)

// DefaultDSN は docker compose で立ち上げる PostgreSQL の接続先です。
// 環境変数 DATABASE_URL があれば、そちらを使います。
const DefaultDSN = "postgres://postgres:postgres@localhost:5432/orm?sslmode=disable"

// QueryCounter は、DBに届いたSQLの数を数えます。
// pgx の Tracer という仕組みで、SQLが送られるたびに TraceQueryStart が呼ばれます。
type QueryCounter struct{ n atomic.Int64 }

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *QueryCounter) Reset()       { c.n.Store(0) }
func (c *QueryCounter) Count() int64 { return c.n.Load() }

// Open は、SQLの数を数える *sql.DB を開き、スキーマを作り直します。
// テーブルを毎回作り直すので、テストの順番に結果が左右されません。
func Open(tb testing.TB) (*sql.DB, *QueryCounter) {
	return OpenWithMode(tb, 0)
}

// OpenWithMode は、pgx がSQLをDBに送る方式（QueryExecMode）を指定して開きます。
// 0 を渡すと pgx の初期設定（QueryExecModeCacheStatement）のままです。
//
// 初期設定の pgx は、SQLの文字列ごとに「準備済みステートメント」を作ってキャッシュします。
// 値を ? や $1 で渡すライブラリなら、同じSQLの文字列が繰り返し使われるのでキャッシュが効きます。
// Bun のように値をSQLの文字列に埋め込むライブラリでは、値が変わるたびに別の文字列になり、
// 毎回ステートメントを作り直すことになります（README の「ベンチマークの落とし穴」を参照）。
func OpenWithMode(tb testing.TB, mode pgx.QueryExecMode) (*sql.DB, *QueryCounter) {
	tb.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = DefaultDSN
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		tb.Fatal(err)
	}
	if mode != 0 {
		cfg.DefaultQueryExecMode = mode
	}
	counter := &QueryCounter{}
	cfg.Tracer = counter

	sqlDB := stdlib.OpenDB(*cfg)
	tb.Cleanup(func() { sqlDB.Close() })

	if err := sqlDB.Ping(); err != nil {
		tb.Skipf("PostgreSQL に接続できないのでスキップします（docker compose up -d で起動できます）: %v", err)
	}
	reset := "DROP TABLE IF EXISTS post_tags, tags, posts, users CASCADE;\n" + db.Schema
	if _, err := sqlDB.Exec(reset); err != nil {
		tb.Fatal(err)
	}
	counter.Reset()
	return sqlDB, counter
}
