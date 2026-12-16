// Package gormstore は、GORM で Store を実装します。
//
// GORM は Go で一番使われている ORM です。
// Go の構造体をテーブルに対応させ、メソッドをつなげて書くとSQLを組み立ててくれます。
// SQLを書かずに済む反面、どんなSQLが送られるかはコードから見えにくくなります。
package gormstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

// 以下の構造体が、テーブルとの対応表です。フィールド名から列名が決まります（UserID → user_id）。

type User struct {
	ID        int64
	Name      string
	Email     string
	CreatedAt time.Time
}

type Post struct {
	ID        int64
	UserID    int64
	Title     string
	Body      string
	CreatedAt time.Time
	Author    User  `gorm:"foreignKey:UserID"`   // posts.user_id → users.id
	Tags      []Tag `gorm:"many2many:post_tags"` // 中間テーブル post_tags を通した多対多
}

type Tag struct {
	ID   int64
	Name string
}

type PostTag struct {
	PostID int64
	TagID  int64
}

type Store struct{ db *gorm.DB }

// New は、すでに開いている *sql.DB を GORM に渡します。
//
// SkipDefaultTransaction を true にしています。
// GORM は初期設定だと、INSERT や UPDATE のたびに自動で BEGIN と COMMIT を送ります。
// 1件のINSERTでもSQLが3回になり、ベンチマークで GORM だけが不利になるので切っています。
// 複数のSQLをまとめたいときは、CreatePostWithTags のように自分でトランザクションを書きます。
func New(sqlDB *sql.DB) (*Store, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Discard,
	})
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) CreateUser(ctx context.Context, u model.NewUser) (model.User, error) {
	row := User{Name: u.Name, Email: u.Email}
	// Create は INSERT ... RETURNING を送り、IDと作成日時を row に書き戻します。
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return model.User{}, err
	}
	return toUser(row), nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (model.User, error) {
	var row User
	err := s.db.WithContext(ctx).First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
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
	// スライスを渡すと、1回の INSERT ... VALUES (...), (...), ... にまとめてくれます。
	return s.db.WithContext(ctx).Create(&rows).Error
}

// CreatePostWithTags は db.Transaction を使います。
// 渡した関数がエラーを返すと ROLLBACK、nil を返すと COMMIT を GORM が送ります。
func (s *Store) CreatePostWithTags(ctx context.Context, userID int64, title, body string, tags []string) (model.Post, error) {
	post := Post{UserID: userID, Title: title, Body: body}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Omit(clause.Associations) で、Author や Tags を自動で保存しないようにします。
		if err := tx.Omit(clause.Associations).Create(&post).Error; err != nil {
			return err
		}
		for _, name := range tags {
			tag := Tag{Name: name}
			// 同じ名前のタグがあれば、それのIDを使います（upsert）。
			err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "name"}},
				DoUpdates: clause.AssignmentColumns([]string{"name"}),
			}).Create(&tag).Error
			if err != nil {
				return err
			}
			if err := tx.Create(&PostTag{PostID: post.ID, TagID: tag.ID}).Error; err != nil {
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

// ListRecentPosts は Preload を使います。
// Preload は「記事を全部取ったあと、関連する行を IN (...) でまとめて取る」機能です。
// 送られるSQLは、記事・書いた人・中間テーブル・タグの4回です。
func (s *Store) ListRecentPosts(ctx context.Context, limit int) ([]model.PostDetail, error) {
	var posts []Post
	err := s.db.WithContext(ctx).
		Preload("Author").
		Preload("Tags", func(db *gorm.DB) *gorm.DB { return db.Order("name") }).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&posts).Error
	if err != nil {
		return nil, err
	}
	out := make([]model.PostDetail, len(posts))
	for i, p := range posts {
		out[i] = model.PostDetail{Post: toPost(p), Author: toUser(p.Author), Tags: make([]string, len(p.Tags))}
		for j, t := range p.Tags {
			out[i].Tags[j] = t.Name
		}
	}
	return out, nil
}

// ListRecentPostsNaive は、N+1問題を再現するためだけの、わざと悪い書き方です。
// 記事を取ったあと、記事1件ごとに書いた人とタグを取りに行くので、SQLの数が記事の数に比例して増えます。
func (s *Store) ListRecentPostsNaive(ctx context.Context, limit int) ([]model.PostDetail, error) {
	db := s.db.WithContext(ctx)
	var posts []Post
	if err := db.Order("created_at DESC, id DESC").Limit(limit).Find(&posts).Error; err != nil {
		return nil, err
	}
	out := make([]model.PostDetail, len(posts))
	for i, p := range posts {
		var author User
		if err := db.First(&author, p.UserID).Error; err != nil { // 記事ごとに1回
			return nil, err
		}
		var names []string
		err := db.Table("tags").
			Joins("JOIN post_tags ON post_tags.tag_id = tags.id").
			Where("post_tags.post_id = ?", p.ID).
			Order("tags.name").
			Pluck("tags.name", &names).Error // 記事ごとにもう1回
		if err != nil {
			return nil, err
		}
		out[i] = model.PostDetail{Post: toPost(p), Author: toUser(author), Tags: names}
	}
	return out, nil
}

func toUser(u User) model.User {
	return model.User{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}

func toPost(p Post) model.Post {
	return model.Post{ID: p.ID, UserID: p.UserID, Title: p.Title, Body: p.Body, CreatedAt: p.CreatedAt}
}
