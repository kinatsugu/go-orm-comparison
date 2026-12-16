// Package entstore は、ent で Store を実装します。
//
// ent は Meta（旧Facebook）が作った ORM です。
// スキーマをGoのコード（ent/schema）で書き、そこからクエリ用のコードを自動で作ります。
// 作られたコードには型が付くので、存在しない列名を書くとコンパイルの時点でエラーになります。
package entstore

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"github.com/kinatsugu/go-orm-comparison/internal/entstore/ent"
	"github.com/kinatsugu/go-orm-comparison/internal/entstore/ent/post"
	"github.com/kinatsugu/go-orm-comparison/internal/entstore/ent/tag"
	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

type Store struct{ client *ent.Client }

func New(db *sql.DB) *Store {
	drv := entsql.OpenDB(dialect.Postgres, db)
	return &Store{client: ent.NewClient(ent.Driver(drv))}
}

func (s *Store) CreateUser(ctx context.Context, u model.NewUser) (model.User, error) {
	row, err := s.client.User.Create().SetName(u.Name).SetEmail(u.Email).Save(ctx)
	if err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (model.User, error) {
	row, err := s.client.User.Get(ctx, id)
	if ent.IsNotFound(err) {
		return model.User{}, model.ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) BulkCreateUsers(ctx context.Context, users []model.NewUser) error {
	builders := make([]*ent.UserCreate, len(users))
	for i, u := range users {
		builders[i] = s.client.User.Create().SetName(u.Name).SetEmail(u.Email)
	}
	// CreateBulk は、1回の INSERT にまとめて送ります。
	return s.client.User.CreateBulk(builders...).Exec(ctx)
}

// CreatePostWithTags は client.Tx でトランザクションを始めます。
// tx から作ったクエリはすべて同じトランザクションの中で実行されます。
//
// ent はスキーマの MaxLen(32) を、DBに送る前にGoの側で検査します。
// そのため長すぎるタグ名は、DBに届く前に「バリデーションエラー」になります。
func (s *Store) CreatePostWithTags(ctx context.Context, userID int64, title, body string, tags []string) (model.Post, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return model.Post{}, err
	}
	defer tx.Rollback() // Commit のあとなら何もしません

	p, err := tx.Post.Create().SetUserID(userID).SetTitle(title).SetBody(body).Save(ctx)
	if err != nil {
		return model.Post{}, err
	}
	tagIDs := make([]int64, 0, len(tags))
	for _, name := range tags {
		// 同じ名前のタグがあれば、それのIDを使います（upsert）。
		id, err := tx.Tag.Create().SetName(name).
			OnConflictColumns(tag.FieldName).UpdateName().
			ID(ctx)
		if err != nil {
			return model.Post{}, fmt.Errorf("tag %q: %w", name, err)
		}
		tagIDs = append(tagIDs, id)
	}
	if len(tagIDs) > 0 {
		if err := tx.Post.UpdateOne(p).AddTagIDs(tagIDs...).Exec(ctx); err != nil {
			return model.Post{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Post{}, err
	}
	return toPost(p), nil
}

// ListRecentPosts は WithAuthor と WithTags を使います（ent では「Eager Loading」と呼びます）。
// 記事を取ったあと、書いた人とタグをそれぞれ IN (...) でまとめて取ります。
func (s *Store) ListRecentPosts(ctx context.Context, limit int) ([]model.PostDetail, error) {
	posts, err := s.client.Post.Query().
		WithAuthor().
		WithTags(func(q *ent.TagQuery) { q.Order(ent.Asc(tag.FieldName)) }).
		Order(ent.Desc(post.FieldCreatedAt), ent.Desc(post.FieldID)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.PostDetail, len(posts))
	for i, p := range posts {
		out[i] = model.PostDetail{Post: toPost(p), Author: toUser(p.Edges.Author), Tags: make([]string, len(p.Edges.Tags))}
		for j, t := range p.Edges.Tags {
			out[i].Tags[j] = t.Name
		}
	}
	return out, nil
}

func toUser(u *ent.User) model.User {
	return model.User{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}

func toPost(p *ent.Post) model.Post {
	return model.Post{ID: p.ID, UserID: p.UserID, Title: p.Title, Body: p.Body, CreatedAt: p.CreatedAt}
}
