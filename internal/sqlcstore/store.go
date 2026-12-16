// Package sqlcstore は、sqlc で Store を実装します。
//
// sqlc は ORM ではなく、コード生成ツールです。
// 自分で書いたSQL（query.sql）から、型の付いたGoの関数（sqlcgen パッケージ）を作ります。
// SQLをそのまま書くので、DBに何が送られるかがコードを見れば分かります。
package sqlcstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/kinatsugu/go-orm-comparison/internal/model"
	"github.com/kinatsugu/go-orm-comparison/internal/sqlcstore/sqlcgen"
)

type Store struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

func New(db *sql.DB) *Store {
	return &Store{db: db, q: sqlcgen.New(db)}
}

func (s *Store) CreateUser(ctx context.Context, u model.NewUser) (model.User, error) {
	row, err := s.q.CreateUser(ctx, sqlcgen.CreateUserParams{Name: u.Name, Email: u.Email})
	if err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (model.User, error) {
	row, err := s.q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, model.ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) BulkCreateUsers(ctx context.Context, users []model.NewUser) error {
	p := sqlcgen.BulkCreateUsersParams{
		Names:  make([]string, len(users)),
		Emails: make([]string, len(users)),
	}
	for i, u := range users {
		p.Names[i], p.Emails[i] = u.Name, u.Email
	}
	return s.q.BulkCreateUsers(ctx, p)
}

// CreatePostWithTags では、トランザクションを自分で開始・確定・取り消しします。
// sqlc はトランザクションの面倒を見ないので、database/sql の機能をそのまま使います。
func (s *Store) CreatePostWithTags(ctx context.Context, userID int64, title, body string, tags []string) (model.Post, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Post{}, err
	}
	// Commit のあとに Rollback を呼んでも何も起きません。
	// 途中で return したときに取り消し忘れを防ぐため、最初に defer しておきます。
	defer tx.Rollback()

	q := s.q.WithTx(tx)
	post, err := q.CreatePost(ctx, sqlcgen.CreatePostParams{UserID: userID, Title: title, Body: body})
	if err != nil {
		return model.Post{}, err
	}
	for _, name := range tags {
		tagID, err := q.UpsertTag(ctx, name)
		if err != nil {
			return model.Post{}, fmt.Errorf("tag %q: %w", name, err)
		}
		if err := q.AddPostTag(ctx, sqlcgen.AddPostTagParams{PostID: post.ID, TagID: tagID}); err != nil {
			return model.Post{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Post{}, err
	}
	return toPost(post), nil
}

// ListRecentPosts は、SQLを2回だけ送ります。
//  1. 記事と書いた人を JOIN で取る
//  2. 1で取った記事IDの配列を渡して、タグをまとめて取る
func (s *Store) ListRecentPosts(ctx context.Context, limit int) ([]model.PostDetail, error) {
	rows, err := s.q.ListRecentPostsWithAuthor(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]model.PostDetail, len(rows))
	ids := make([]int64, len(rows))
	index := make(map[int64]int, len(rows)) // 記事ID → out の何番目か
	for i, r := range rows {
		out[i] = model.PostDetail{Post: toPost(r.Post), Author: toUser(r.User), Tags: []string{}}
		ids[i] = r.Post.ID
		index[r.Post.ID] = i
	}

	tagRows, err := s.q.ListTagsByPostIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range tagRows {
		i := index[t.PostID]
		out[i].Tags = append(out[i].Tags, t.Name)
	}
	return out, nil
}

func toUser(u sqlcgen.User) model.User {
	return model.User{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}

func toPost(p sqlcgen.Post) model.Post {
	return model.Post{ID: p.ID, UserID: p.UserID, Title: p.Title, Body: p.Body, CreatedAt: p.CreatedAt}
}
