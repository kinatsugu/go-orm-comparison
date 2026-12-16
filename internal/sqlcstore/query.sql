-- sqlc は、このファイルのSQLを読んで、型の付いたGoの関数を自動で作ります。
-- 「-- name: 関数名 :返り方」のコメントが、作られる関数の名前と戻り値の形を決めます。
--   :one  1行を返す   :many 複数行を返す   :exec 何も返さない

-- name: CreateUser :one
INSERT INTO users (name, email) VALUES ($1, $2)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- 配列を unnest で行に展開して、1回のINSERTで複数行を入れます。
-- name: BulkCreateUsers :exec
INSERT INTO users (name, email)
SELECT unnest(@names::text[]), unnest(@emails::text[]);

-- name: CreatePost :one
INSERT INTO posts (user_id, title, body) VALUES ($1, $2, $3)
RETURNING *;

-- すでに同じ名前のタグがあれば、それのIDを返します（upsert）。
-- name: UpsertTag :one
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
RETURNING id;

-- name: AddPostTag :exec
INSERT INTO post_tags (post_id, tag_id) VALUES ($1, $2);

-- 記事と書いた人は JOIN で1回のSQLで取ります。
-- name: ListRecentPostsWithAuthor :many
SELECT sqlc.embed(posts), sqlc.embed(users)
FROM posts
JOIN users ON users.id = posts.user_id
ORDER BY posts.created_at DESC, posts.id DESC
LIMIT $1;

-- タグは、取ってきた記事IDの配列で1回だけ取ります（記事ごとに取らない）。
-- name: ListTagsByPostIDs :many
SELECT post_tags.post_id, tags.name
FROM post_tags
JOIN tags ON tags.id = post_tags.tag_id
WHERE post_tags.post_id = ANY(@post_ids::bigint[])
ORDER BY post_tags.post_id, tags.name;
