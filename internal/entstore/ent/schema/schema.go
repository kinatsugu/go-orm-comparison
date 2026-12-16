// Package schema は、ent に読ませるスキーマ定義です。
//
// ent では、テーブルの形をGoのコードで書きます。
// `go generate ./...` を実行すると、ent がこの定義から型の付いたクエリ用のコードを作ります。
// 列名とテーブル名は db/schema.sql と同じになるように合わせています。
package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

type User struct{ ent.Schema }

func (User) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("name").MaxLen(64),
		field.String("email").MaxLen(255).Unique(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Edges は、ほかのテーブルとのつながり（リレーション）です。ent ではこれを「エッジ」と呼びます。
func (User) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("posts", Post.Type),
	}
}

type Post struct{ ent.Schema }

func (Post) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("user_id"),
		field.String("title").MaxLen(200),
		field.Text("body"),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (Post) Edges() []ent.Edge {
	return []ent.Edge{
		// 記事は必ず1人の書いた人を持ちます。外部キーは user_id 列です。
		edge.From("author", User.Type).Ref("posts").Field("user_id").Unique().Required(),
		// 記事とタグは多対多です。中間テーブルは post_tags（列は post_id と tag_id）になります。
		edge.To("tags", Tag.Type),
	}
}

type Tag struct{ ent.Schema }

func (Tag) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("name").MaxLen(32).Unique(),
	}
}

func (Tag) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("posts", Post.Type).Ref("tags"),
	}
}
