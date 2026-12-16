// Package model は、4つのライブラリで共通に使う型と、実装すべきメソッドの一覧（Store）を定義します。
//
// 比較を公平にするため、どのライブラリもこの Store インターフェースを実装します。
// テストとベンチマークは Store だけを呼ぶので、中身のライブラリを差し替えても同じ条件で測れます。
package model

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound は、指定したIDの行がないときに返します。
// ライブラリごとに「見つからない」の表し方が違うので、ここで1つにそろえます。
var ErrNotFound = errors.New("not found")

type User struct {
	ID        int64
	Name      string
	Email     string
	CreatedAt time.Time
}

type NewUser struct {
	Name  string
	Email string
}

type Post struct {
	ID        int64
	UserID    int64
	Title     string
	Body      string
	CreatedAt time.Time
}

// PostDetail は、記事に書いた人とタグを付けたものです。一覧画面で表示する単位を想定しています。
type PostDetail struct {
	Post
	Author User
	Tags   []string // 名前の昇順
}

// Store は、各ライブラリが実装するユースケースの一覧です。
type Store interface {
	// CreateUser は、ユーザーを1件作ります。
	CreateUser(ctx context.Context, u NewUser) (User, error)

	// GetUser は、IDでユーザーを1件取ります。なければ ErrNotFound を返します。
	GetUser(ctx context.Context, id int64) (User, error)

	// BulkCreateUsers は、複数のユーザーを1回のINSERTでまとめて作ります。
	BulkCreateUsers(ctx context.Context, users []NewUser) error

	// CreatePostWithTags は、記事の作成とタグ付けを1つのトランザクションで行います。
	// 途中で1つでも失敗したら、記事もタグも保存しません。
	CreatePostWithTags(ctx context.Context, userID int64, title, body string, tags []string) (Post, error)

	// ListRecentPosts は、新しい順に limit 件の記事を、書いた人とタグ付きで返します。
	// 記事ごとにSQLを発行する（N+1問題）と遅くなるので、少ない回数のSQLで取る書き方を比べます。
	ListRecentPosts(ctx context.Context, limit int) ([]PostDetail, error)
}
