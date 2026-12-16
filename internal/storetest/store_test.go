package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/kinatsugu/go-orm-comparison/internal/dbtest"
	"github.com/kinatsugu/go-orm-comparison/internal/gormstore"
	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

func TestCreateAndGetUser(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, _, _ := setup(t, im)
			ctx := context.Background()

			created, err := s.CreateUser(ctx, model.NewUser{Name: "Alice", Email: "alice@example.com"})
			if err != nil {
				t.Fatal(err)
			}
			if created.ID == 0 || created.CreatedAt.IsZero() {
				t.Fatalf("DBが決めた値が戻っていません: %+v", created)
			}

			got, err := s.GetUser(ctx, created.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != "Alice" || got.Email != "alice@example.com" {
				t.Fatalf("got %+v", got)
			}

			if _, err := s.GetUser(ctx, 999999); !errors.Is(err, model.ErrNotFound) {
				t.Fatalf("ないIDでは ErrNotFound を返すはずですが、%v でした", err)
			}
		})
	}
}

func TestBulkCreateUsersSendsOneInsert(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, db, counter := setup(t, im)
			users := make([]model.NewUser, 100)
			for i := range users {
				users[i] = model.NewUser{Name: fmt.Sprintf("user%d", i), Email: fmt.Sprintf("user%d@example.com", i)}
			}

			counter.Reset()
			if err := s.BulkCreateUsers(context.Background(), users); err != nil {
				t.Fatal(err)
			}
			if got := counter.Count(); got != 1 {
				t.Errorf("100件を1回のSQLで入れるはずですが、%d回送られました", got)
			}
			if n := countRows(t, db, "users"); n != 100 {
				t.Errorf("users は100行のはずですが、%d行でした", n)
			}
		})
	}
}

func TestCreatePostWithTagsCommits(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, db, _ := setup(t, im)
			ctx := context.Background()
			u := mustCreateUser(t, s, "bob")

			if _, err := s.CreatePostWithTags(ctx, u.ID, "first", "body", []string{"go", "sql"}); err != nil {
				t.Fatal(err)
			}
			// 2つ目の記事では、既存の "go" タグを使い回せることを確かめます（upsert）。
			if _, err := s.CreatePostWithTags(ctx, u.ID, "second", "body", []string{"go", "orm"}); err != nil {
				t.Fatal(err)
			}
			if n := countRows(t, db, "tags"); n != 3 {
				t.Errorf("タグは go, sql, orm の3行のはずですが、%d行でした", n)
			}
			if n := countRows(t, db, "post_tags"); n != 4 {
				t.Errorf("post_tags は4行のはずですが、%d行でした", n)
			}
		})
	}
}

// TestCreatePostWithTagsRollsBack は、途中で失敗したら何も残らないことを確かめます。
// 3つ目のタグ名を33文字にして、tags.name VARCHAR(32) の制限で失敗させます。
// その時点で記事とタグ2つはもう INSERT 済みなので、ROLLBACK されないと残ってしまいます。
func TestCreatePostWithTagsRollsBack(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, db, _ := setup(t, im)
			u := mustCreateUser(t, s, "carol")

			tooLong := strings.Repeat("x", 33)
			_, err := s.CreatePostWithTags(context.Background(), u.ID, "title", "body", []string{"ok1", "ok2", tooLong})
			if err == nil {
				t.Fatal("33文字のタグ名でエラーになるはずが、成功しました")
			}
			t.Logf("エラー: %v", err)

			for _, table := range []string{"posts", "tags", "post_tags"} {
				if n := countRows(t, db, table); n != 0 {
					t.Errorf("ROLLBACK されたので %s は0行のはずですが、%d行残っています", table, n)
				}
			}
		})
	}
}

func TestListRecentPosts(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, _, counter := setup(t, im)
			seed(t, s, 5, 4)

			counter.Reset()
			got, err := s.ListRecentPosts(context.Background(), 10)
			if err != nil {
				t.Fatal(err)
			}
			queries := counter.Count()

			if len(got) != 10 {
				t.Fatalf("10件のはずですが、%d件でした", len(got))
			}
			// 新しい順に並んでいるか（seed は post-19 を最後に作る）
			if got[0].Title != "post-19" || got[9].Title != "post-10" {
				t.Errorf("並び順が違います: 先頭 %q、末尾 %q", got[0].Title, got[9].Title)
			}
			for _, p := range got {
				if p.Author.ID != p.UserID || p.Author.Name == "" {
					t.Errorf("%s の書いた人が正しく入っていません: %+v", p.Title, p.Author)
				}
				if len(p.Tags) != 2 || !slices.IsSorted(p.Tags) {
					t.Errorf("%s のタグは名前順に2つのはずですが、%v でした", p.Title, p.Tags)
				}
			}

			t.Logf("記事10件を取るのに送ったSQL: %d回", queries)
			if queries != im.listQueries {
				t.Errorf("SQLは%d回のはずですが、%d回でした", im.listQueries, queries)
			}
		})
	}
}

// TestNPlusOneProblem は、N+1問題を数字で見せるためのテストです。
// 記事ごとにSQLを送る書き方では、記事の数 N に対して 1 + 2N 回のSQLが送られます。
func TestNPlusOneProblem(t *testing.T) {
	db, counter := dbtest.Open(t)
	s, err := gormstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, s, 5, 20)

	for _, n := range []int{10, 50, 100} {
		counter.Reset()
		if _, err := s.ListRecentPostsNaive(context.Background(), n); err != nil {
			t.Fatal(err)
		}
		naive := counter.Count()

		counter.Reset()
		if _, err := s.ListRecentPosts(context.Background(), n); err != nil {
			t.Fatal(err)
		}
		preload := counter.Count()

		t.Logf("記事%3d件: 1件ずつ取る書き方 %3d回 / Preload %d回", n, naive, preload)
		if naive != int64(1+2*n) {
			t.Errorf("1件ずつ取る書き方は 1+2×%d = %d回のはずですが、%d回でした", n, 1+2*n, naive)
		}
	}
}

// TestQueriesPerWrite は、書き込み1回あたりに送るSQLの数を比べます。
// BEGIN と COMMIT も1回として数えます。
func TestQueriesPerWrite(t *testing.T) {
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			s, _, counter := setup(t, im)
			u := mustCreateUser(t, s, "dave")

			counter.Reset()
			mustCreateUser(t, s, "erin")
			createUser := counter.Count()

			counter.Reset()
			if _, err := s.CreatePostWithTags(context.Background(), u.ID, "t", "b", []string{"a", "b"}); err != nil {
				t.Fatal(err)
			}
			createPost := counter.Count()

			t.Logf("CreateUser: %d回 / CreatePostWithTags（タグ2つ）: %d回", createUser, createPost)
			if createUser != 1 {
				t.Errorf("CreateUser は1回のはずですが、%d回でした", createUser)
			}
		})
	}
}

// TestGormDefaultTransaction は、GORM の初期設定で INSERT 1件に何回SQLが送られるかを見せます。
// gormstore.New は SkipDefaultTransaction: true にしているので、ここでは初期設定のまま開きます。
func TestGormDefaultTransaction(t *testing.T) {
	db, counter := dbtest.Open(t)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	counter.Reset()
	if err := gdb.Create(&gormstore.User{Name: "frank", Email: "frank@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	t.Logf("初期設定のGORMで INSERT 1件: %d回（BEGIN, INSERT, COMMIT）", counter.Count())
	if counter.Count() != 3 {
		t.Errorf("3回のはずですが、%d回でした", counter.Count())
	}
}
