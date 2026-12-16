package storetest

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

// seed は、users 人のユーザーに postsPerUser 件ずつ記事を書かせ、各記事にタグを2つ付けます。
// 記事のタイトルは作った順に post-0, post-1, ... です。
func seed(tb testing.TB, s model.Store, users, postsPerUser int) {
	tb.Helper()
	ctx := context.Background()
	ids := make([]int64, users)
	for i := range ids {
		ids[i] = mustCreateUser(tb, s, fmt.Sprintf("user%d", i)).ID
	}
	tagPool := []string{"go", "sql", "orm", "db", "test", "bench", "web", "api"}
	for i := 0; i < users*postsPerUser; i++ {
		tags := []string{tagPool[i%len(tagPool)], tagPool[(i+3)%len(tagPool)]}
		_, err := s.CreatePostWithTags(ctx, ids[i%users], fmt.Sprintf("post-%d", i), "本文", tags)
		if err != nil {
			tb.Fatal(err)
		}
	}
}

func mustCreateUser(tb testing.TB, s model.Store, name string) model.User {
	tb.Helper()
	u, err := s.CreateUser(context.Background(), model.NewUser{Name: name, Email: name + "@example.com"})
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

func countRows(tb testing.TB, db *sql.DB, table string) int {
	tb.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		tb.Fatal(err)
	}
	return n
}
