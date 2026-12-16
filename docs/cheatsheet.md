# 書き方早見表：sqlc / GORM / ent / Bun

同じ操作を4つのライブラリでどう書くかを、横に並べて比べられるようにまとめました。
コードはこのリポジトリの実装から、エラー処理などを省いて抜き出しています。全体は各リンク先で読めます。

- sqlc：[internal/sqlcstore](../internal/sqlcstore/store.go)（SQLは [query.sql](../internal/sqlcstore/query.sql)）
- GORM：[internal/gormstore](../internal/gormstore/store.go)
- ent：[internal/entstore](../internal/entstore/store.go)（スキーマは [ent/schema](../internal/entstore/ent/schema/schema.go)）
- Bun：[internal/bunstore](../internal/bunstore/store.go)

## ひと目で比べる

| | sqlc | GORM | ent | Bun |
| --- | --- | --- | --- | --- |
| 書くもの | SQL | Goの構造体＋メソッド | Goのスキーマ＋メソッド | Goの構造体＋メソッド |
| コード生成 | あり（SQLから） | なし | あり（スキーマから） | なし |
| テーブルとの対応の書き方 | SQLファイル | 構造体のフィールド名 | `Fields()` と `Edges()` | 構造体のタグ `bun:"..."` |
| 見つからないときのエラー | `sql.ErrNoRows` | `gorm.ErrRecordNotFound` | `ent.IsNotFound(err)` | `sql.ErrNoRows` |
| トランザクション | `BeginTx` と `Commit` を自分で書く | `db.Transaction(func)` | `client.Tx` と `Commit` を自分で書く | `db.RunInTx(func)` |
| 関連データのまとめ取り | 自分でSQLを書く | `Preload` | `With〇〇` | `Relation` |
| 列名を打ち間違えたら | `sqlc generate` でエラー | 実行するまで分からない | コンパイルでエラー | 実行するまで分からない |

## 1. 準備：テーブルとの対応を書く

`users` テーブルを例にします。

### sqlc

SQLを書くと、`sqlc generate` で構造体と関数が作られます。

```sql
-- name: GetUser :one
SELECT * FROM users WHERE id = $1;
```

### GORM

構造体を書くだけです。フィールド名から列名が決まります（`CreatedAt` → `created_at`）。

```go
type User struct {
	ID        int64
	Name      string
	Email     string
	CreatedAt time.Time
}
```

### ent

スキーマをGoで書き、`go generate` でコードを作ります。

```go
func (User) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("name").MaxLen(64),
		field.String("email").MaxLen(255).Unique(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}
```

### Bun

構造体のタグで、テーブル名と列の性質を書きます。

```go
type User struct {
	bun.BaseModel `bun:"table:users"`
	ID            int64     `bun:",pk,autoincrement"`
	Name          string    `bun:",notnull"`
	Email         string    `bun:",notnull"`
	CreatedAt     time.Time `bun:",nullzero,notnull,default:current_timestamp"`
}
```

## 2. 1件追加する

```go
// sqlc
row, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{Name: "Alice", Email: "alice@example.com"})

// GORM（row に id と created_at が書き戻される）
row := User{Name: "Alice", Email: "alice@example.com"}
err := db.WithContext(ctx).Create(&row).Error

// ent
row, err := client.User.Create().SetName("Alice").SetEmail("alice@example.com").Save(ctx)

// Bun（row に id と created_at が書き戻される）
row := User{Name: "Alice", Email: "alice@example.com"}
_, err := db.NewInsert().Model(&row).Exec(ctx)
```

## 3. IDで1件取る

```go
// sqlc
row, err := q.GetUser(ctx, id)
if errors.Is(err, sql.ErrNoRows) { /* 見つからない */ }

// GORM
var row User
err := db.WithContext(ctx).First(&row, id).Error
if errors.Is(err, gorm.ErrRecordNotFound) { /* 見つからない */ }

// ent
row, err := client.User.Get(ctx, id)
if ent.IsNotFound(err) { /* 見つからない */ }

// Bun
var row User
err := db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx)
if errors.Is(err, sql.ErrNoRows) { /* 見つからない */ }
```

## 4. まとめて追加する（1回のINSERT）

```go
// sqlc：配列を渡し、SQLの unnest で行に展開する
//   INSERT INTO users (name, email) SELECT unnest(@names::text[]), unnest(@emails::text[]);
err := q.BulkCreateUsers(ctx, sqlcgen.BulkCreateUsersParams{Names: names, Emails: emails})

// GORM：スライスを渡す
err := db.WithContext(ctx).Create(&users).Error

// ent：1件ずつビルダーを作って CreateBulk に渡す
builders := make([]*ent.UserCreate, len(users))
for i, u := range users {
	builders[i] = client.User.Create().SetName(u.Name).SetEmail(u.Email)
}
err := client.User.CreateBulk(builders...).Exec(ctx)

// Bun：スライスを渡す
_, err := db.NewInsert().Model(&users).Exec(ctx)
```

## 5. トランザクション

途中で失敗したら全部取り消し（ROLLBACK）、最後まで成功したら確定（COMMIT）します。

```go
// sqlc：自分で開始と確定を書く。最初に defer tx.Rollback() を書いておく
tx, err := db.BeginTx(ctx, nil)
defer tx.Rollback() // Commit のあとに呼んでも何も起きない
qtx := q.WithTx(tx)
// ... qtx で処理 ...
err = tx.Commit()

// GORM：関数を渡す。エラーを返すと ROLLBACK、nil を返すと COMMIT
err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
	// ... tx で処理 ...
	return nil
})

// ent：自分で開始と確定を書く
tx, err := client.Tx(ctx)
defer tx.Rollback()
// ... tx.Post.Create() などで処理 ...
err = tx.Commit()

// Bun：関数を渡す。エラーを返すと ROLLBACK、nil を返すと COMMIT
err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
	// ... tx で処理 ...
	return nil
})
```

## 6. 「なければ追加、あれば既存を使う」（upsert）

タグ名が重複したら、既存のタグのIDを返します。

```go
// sqlc：SQLの ON CONFLICT をそのまま書く
//   INSERT INTO tags (name) VALUES ($1)
//   ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id;
tagID, err := q.UpsertTag(ctx, name)

// GORM：clause.OnConflict を付ける
tag := Tag{Name: name}
err := tx.Clauses(clause.OnConflict{
	Columns:   []clause.Column{{Name: "name"}},
	DoUpdates: clause.AssignmentColumns([]string{"name"}),
}).Create(&tag).Error

// ent：コード生成で --feature sql/upsert を有効にしておく
tagID, err := tx.Tag.Create().SetName(name).
	OnConflictColumns(tag.FieldName).UpdateName().
	ID(ctx)

// Bun：SQLの文法に近いメソッドで書く
tag := Tag{Name: name}
_, err := tx.NewInsert().Model(&tag).
	On("CONFLICT (name) DO UPDATE").
	Set("name = EXCLUDED.name").
	Returning("id").
	Exec(ctx)
```

## 7. 関連データをまとめて取る（N+1問題を避ける）

記事の一覧を、書いた人とタグ付きで取ります。1件ずつ取りに行くとSQLが記事の数だけ増えるので、まとめて取ります。

### sqlc

JOIN と `ANY(配列)` のSQLを自分で書きます。SQLは2回です。

```sql
-- name: ListRecentPostsWithAuthor :many
SELECT sqlc.embed(posts), sqlc.embed(users)
FROM posts JOIN users ON users.id = posts.user_id
ORDER BY posts.created_at DESC LIMIT $1;

-- name: ListTagsByPostIDs :many
SELECT post_tags.post_id, tags.name
FROM post_tags JOIN tags ON tags.id = post_tags.tag_id
WHERE post_tags.post_id = ANY(@post_ids::bigint[]);
```

### GORM

構造体にリレーションを書き、`Preload` で取ります。SQLは4回です。

```go
type Post struct {
	// ...
	Author User  `gorm:"foreignKey:UserID"`
	Tags   []Tag `gorm:"many2many:post_tags"`
}

err := db.Preload("Author").
	Preload("Tags", func(db *gorm.DB) *gorm.DB { return db.Order("name") }).
	Order("created_at DESC").Limit(limit).
	Find(&posts).Error
```

### ent

スキーマに `Edges()` を書き、`WithAuthor` と `WithTags` で取ります。SQLは3回です。

```go
posts, err := client.Post.Query().
	WithAuthor().
	WithTags(func(q *ent.TagQuery) { q.Order(ent.Asc(tag.FieldName)) }).
	Order(ent.Desc(post.FieldCreatedAt)).
	Limit(limit).
	All(ctx)
// 結果は posts[i].Edges.Author と posts[i].Edges.Tags に入る
```

### Bun

構造体のタグにリレーションを書き、`Relation` で取ります。SQLは2回です。

```go
type Post struct {
	// ...
	Author *User `bun:"rel:belongs-to,join:user_id=id"`
	Tags   []Tag `bun:"m2m:post_tags,join:Post=Tag"`
}

err := db.NewSelect().Model(&posts).
	Relation("Author").
	Relation("Tags", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("tag.name ASC") }).
	Order("post.created_at DESC").Limit(int64(limit)).
	Scan(ctx)
```

## 8. つまずきやすい点

- GORM は初期設定だと、INSERT や UPDATE のたびに BEGIN と COMMIT を自動で送ります。不要なら `gorm.Config{SkipDefaultTransaction: true}` で切ります。
- GORM で `Create` に関連データ（`Author` や `Tags`）が入った構造体を渡すと、関連データも自動で保存されます。保存したくないときは `Omit(clause.Associations)` を付けます。
- ent はスキーマの `MaxLen` などをDBに送る前に検査します。そのため、返ってくるのは `validator failed` という ent のエラーです。
- ent の upsert（`OnConflict`）はコード生成のときに `--feature sql/upsert` を付けないと使えません。
- Bun は値をSQLの文字列に埋め込んで送ります。pgx の初期設定と組み合わせると書き込みが遅くなることがあります（[README の「ベンチマークの落とし穴」](../README.md#ベンチマークの落とし穴bun-はドライバの設定で結果が大きく変わる)）。
- Bun で多対多のリレーションを使うときは、中間テーブルの構造体を `db.RegisterModel` で登録しておく必要があります。
