// Package bunstore は、Bun で Store を実装します。
//
// Bun は「SQLファーストな ORM」を名乗るライブラリです。
// メソッドの名前が SQL の文法とほぼ同じ（NewSelect、Where、Join など）なので、
// SQLを知っている人なら、どんなSQLになるかを想像しながら書けます。
package bunstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

// 構造体のタグ `bun:"..."` で、テーブル名・列・リレーションを指定します。

type User struct {
	bun.BaseModel `bun:"table:users"`
	ID            int64     `bun:",pk,autoincrement"`
	Name          string    `bun:",notnull"`
	Email         string    `bun:",notnull"`
	CreatedAt     time.Time `bun:",nullzero,notnull,default:current_timestamp"`
}

type Post struct {
	bun.BaseModel `bun:"table:posts"`
	ID            int64     `bun:",pk,autoincrement"`
	UserID        int64     `bun:",notnull"`
	Title         string    `bun:",notnull"`
	Body          string    `bun:",notnull"`
	CreatedAt     time.Time `bun:",nullzero,notnull,default:current_timestamp"`
	Author        *User     `bun:"rel:belongs-to,join:user_id=id"` // posts.user_id → users.id
	Tags          []Tag     `bun:"m2m:post_tags,join:Post=Tag"`    // post_tags を通した多対多
}

type Tag struct {
	bun.BaseModel `bun:"table:tags"`
	ID            int64  `bun:",pk,autoincrement"`
	Name          string `bun:",notnull"`
}

// PostTag は中間テーブルです。多対多のリレーションを使うには、事前に RegisterModel で登録します。
type PostTag struct {
	bun.BaseModel `bun:"table:post_tags"`
	PostID        int64 `bun:",pk"`
	Post          *Post `bun:"rel:belongs-to,join:post_id=id"`
	TagID         int64 `bun:",pk"`
	Tag           *Tag  `bun:"rel:belongs-to,join:tag_id=id"`
}

type Store struct{ db *bun.DB }

func New(sqlDB *sql.DB) *Store {
	db := bun.NewDB(sqlDB, pgdialect.New())
	db.RegisterModel((*PostTag)(nil))
	return &Store{db: db}
}

func (s *Store) CreateUser(ctx context.Context, u model.NewUser) (model.User, error) {
	row := User{Name: u.Name, Email: u.Email}
	// INSERT ... RETURNING で、DBが決めた id と created_at を row に書き戻します。
	if _, err := s.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (model.User, error) {
	var row User
	err := s.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, model.ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) BulkCreateUsers(ctx context.Context, users []model.NewUser) error {
	rows := make([]User, len(users))
	for i, u := range users {
		rows[i] = User{Name: u.Name, Email: u.Email}
	}
	// スライスを渡すと、1回の INSERT ... VALUES (...), (...), ... になります。
	_, err := s.db.NewInsert().Model(&rows).Exec(ctx)
	return err
}

// CreatePostWithTags は RunInTx を使います。
// 渡した関数がエラーを返すと ROLLBACK、nil を返すと COMMIT を Bun が送ります。
func (s *Store) CreatePostWithTags(ctx context.Context, userID int64, title, body string, tags []string) (model.Post, error) {
	post := Post{UserID: userID, Title: title, Body: body}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(&post).Exec(ctx); err != nil {
			return err
		}
		for _, name := range tags {
			tag := Tag{Name: name}
			// 同じ名前のタグがあれば、それのIDを使います（upsert）。SQLの書き方がほぼそのまま出てきます。
			_, err := tx.NewInsert().Model(&tag).
				On("CONFLICT (name) DO UPDATE").
				Set("name = EXCLUDED.name").
				Returning("id").
				Exec(ctx)
			if err != nil {
				return err
			}
			if _, err := tx.NewInsert().Model(&PostTag{PostID: post.ID, TagID: tag.ID}).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return model.Post{}, err
	}
	return toPost(post), nil
}

// ListRecentPosts は Relation を使います。
// 書いた人（belongs-to）は JOIN で記事と同じSQLの中で取り、タグ（多対多）は別のSQLでまとめて取ります。
// 送られるSQLは2回です。
func (s *Store) ListRecentPosts(ctx context.Context, limit int) ([]model.PostDetail, error) {
	var posts []Post
	err := s.db.NewSelect().
		Model(&posts).
		Relation("Author").
		Relation("Tags", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("tag.name ASC") }).
		Order("post.created_at DESC", "post.id DESC").
		Limit(int64(limit)).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.PostDetail, len(posts))
	for i, p := range posts {
		out[i] = model.PostDetail{Post: toPost(p), Author: toUser(*p.Author), Tags: make([]string, len(p.Tags))}
		for j, t := range p.Tags {
			out[i].Tags[j] = t.Name
		}
	}
	return out, nil
}

func toUser(u User) model.User {
	return model.User{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}

func toPost(p Post) model.Post {
	return model.Post{ID: p.ID, UserID: p.UserID, Title: p.Title, Body: p.Body, CreatedAt: p.CreatedAt}
}
