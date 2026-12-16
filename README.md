# Go のDBライブラリ比較：sqlc / GORM / ent / Bun

Go でデータベースを扱うときによく使われる4つのライブラリを、**同じテーブル**と**同じ機能**で実装して比べたリポジトリです。
どんな場面でどれを選べばよいかを、テストとベンチマークの数字をもとに説明します。

## 結論

| こんなときは | おすすめ | 理由 |
| --- | --- | --- |
| SQLを自分で書きたい。速さとメモリを重視する | **sqlc** | どの測定でも最速か最速に近く、メモリの使用量も一番少ない |
| とにかく早く書き始めたい | **GORM** | 構造体を渡すだけで基本の操作が書ける。ただし初期設定のままだとSQLが余計に送られるので、設定を確かめる必要がある |
| テーブルやリレーションが多い。型でミスを防ぎたい | **ent** | 列名の打ち間違いがコンパイル時に分かる。DBに送る前に値の長さなどを検査する |
| SQLに近い書き方で、ORMの便利さも欲しい | **Bun** | メソッド名がSQLとほぼ同じ。ただしドライバの設定で速さが大きく変わる |

この表の根拠は下の「結果」で順番に説明します。

各ライブラリの書き方を操作ごとに横並びで見たいときは、[書き方早見表](docs/cheatsheet.md)を読んでください。

## 用語の説明

- ORM（Object-Relational Mapping）はプログラムの「構造体」とDBの「テーブル」を対応させて、SQLを書かずにDBを操作できるようにする仕組みです。
- N+1問題は一覧の表示で起きやすい問題です。一覧を取る1回のSQLのあとに、1件ごとに関連データを取るSQLを N 回送ってしまいます。100件なら101回になり、件数に比例して遅くなります。
- トランザクションは複数の処理を「全部成功」か「全部なかったことにする」かのどちらかにまとめる仕組みです。確定することを COMMIT、取り消すことを ROLLBACK と呼びます。
- マイグレーションはテーブルの作成や列の追加など、DBの形の変更を管理する仕組みです。

## 比べたライブラリ

| ライブラリ | 種類 | 書き方 |
| --- | --- | --- |
| [sqlc](https://sqlc.dev/) v1.31 | コード生成 | SQLを書くと、それを呼ぶGoの関数が自動で作られる |
| [GORM](https://gorm.io/) v1.31 | ORM | 構造体を渡して、メソッドをつなげて書く |
| [ent](https://entgo.io/) v0.14 | ORM＋コード生成 | スキーマをGoで書くと、型の付いたクエリ用のコードが自動で作られる |
| [Bun](https://bun.uptrace.dev/) v1.3 | ORM | SQLとほぼ同じ名前のメソッドをつなげて書く |

## 比べ方

ブログを題材にしました。ユーザーが記事を書き、記事にタグを付けます。テーブルは [db/schema.sql](db/schema.sql) の4つです。

```mermaid
erDiagram
    users ||--o{ posts : "書く"
    posts ||--o{ post_tags : ""
    tags  ||--o{ post_tags : ""
    users { bigint id string name string email }
    posts { bigint id bigint user_id string title text body }
    tags  { bigint id string name "32文字まで" }
    post_tags { bigint post_id bigint tag_id }
```

4つのライブラリはどれも [`model.Store`](internal/model/model.go) という同じインターフェースを実装します。
テストとベンチマークは `Store` だけを呼ぶので、中身を差し替えても同じ条件で比べられます。

```mermaid
flowchart LR
    T["テストとベンチマーク<br>internal/storetest"] --> S{{"model.Store<br>（共通のインターフェース）"}}
    S --> A[sqlcstore] & B[gormstore] & C[entstore] & D[bunstore]
    A & B & C & D --> P["*sql.DB<br>（pgx ドライバ＋SQLを数える仕組み）"]
    P --> DB[(PostgreSQL 16)]
```

どのライブラリにも同じ `*sql.DB` を渡しています。ドライバ（DBと通信する部品）をそろえると、差が出たときにライブラリの違いだと言えるからです。
また、ドライバにSQLの回数を数える仕組み（[`dbtest.QueryCounter`](internal/dbtest/dbtest.go)）を入れて、それぞれが何回SQLを送ったかをテストで確かめています。

実装した機能は次の5つです。

| 機能 | 確かめること |
| --- | --- |
| `CreateUser` / `GetUser` | 基本の追加と取得。見つからないときのエラーの扱い |
| `BulkCreateUsers` | 100件を1回のSQLでまとめて追加できるか |
| `CreatePostWithTags` | 記事とタグの保存を1つのトランザクションにまとめられるか |
| `ListRecentPosts` | 記事の一覧を、書いた人とタグ付きで、少ないSQLで取れるか（N+1問題） |

## 結果

### 1. N+1問題：一覧を取るのに何回SQLを送るか

まず、N+1問題がどれくらい効くかを確かめました。GORM でわざと1件ずつ取る書き方（[`ListRecentPostsNaive`](internal/gormstore/store.go)）と、まとめて取る書き方（`Preload`）を比べた結果です。

| 記事の件数 | 1件ずつ取る書き方 | まとめて取る書き方 |
| ---: | ---: | ---: |
| 10件 | 21回 | 4回 |
| 50件 | 101回 | 4回 |
| 100件 | 201回 | 4回 |

1件ずつ取ると、記事1件につき「書いた人」と「タグ」で2回ずつSQLが増えます。まとめて取れば、件数が増えても回数は変わりません。

次に、4つのライブラリでまとめて取る書き方を比べました。記事10件を取ったときのSQLの回数です。

| ライブラリ | 回数 | 取り方 |
| --- | ---: | --- |
| sqlc | 2回 | 記事と書いた人を JOIN で1回、タグを記事IDの配列で1回。自分でSQLを書く |
| Bun | 2回 | `Relation`。書いた人は JOIN、タグは別のSQLで取る |
| ent | 3回 | `WithAuthor` と `WithTags`。記事、書いた人、タグをそれぞれ1回ずつ取る |
| GORM | 4回 | `Preload`。記事、書いた人、中間テーブル、タグをそれぞれ1回ずつ取る |

どのライブラリでも、N+1問題を避ける書き方が用意されています。
ただし sqlc 以外ではメソッドの書き方からSQLの回数が分かりません。回数を知るにはログを見るか、このリポジトリのように数える必要があります。

### 2. トランザクション：途中で失敗したら全部取り消せるか

記事を保存したあと、3つ目のタグを33文字にして、わざと失敗させました（`tags.name` は32文字まで）。
4つとも ROLLBACK され、記事もタグも残りませんでした（[`TestCreatePostWithTagsRollsBack`](internal/storetest/store_test.go)）。

違いが出たのは、エラーを見つける場所です。

| ライブラリ | どこで見つけたか | エラーメッセージ |
| --- | --- | --- |
| sqlc / GORM / Bun | DB | `value too long for type character varying(32)` |
| ent | Go（DBに送る前） | `validator failed for field "Tag.name": value is greater than the required length` |

ent はスキーマに書いた `MaxLen(32)` を使って、DBに送る前に値を検査します。そのぶんDBとのやり取りが1回減ります。

トランザクションの書き方も2通りに分かれます。

- 関数を渡す方式（GORM の `Transaction`、Bun の `RunInTx`）：渡した関数がエラーを返すと ROLLBACK、nil を返すと COMMIT をライブラリが送ります。COMMIT の書き忘れが起きません。
- 自分で開始と確定を書く方式（sqlc、ent）：`BeginTx`（ent は `client.Tx`）で始め、最後に `Commit` を呼びます。最初に `defer tx.Rollback()` を書いておくと、途中で return したときに自動で取り消されます。

#### GORM の初期設定に注意

GORM は初期設定のままだと、INSERT 1件のたびに BEGIN と COMMIT を自動で送ります。1件の追加でSQLが3回になります（[`TestGormDefaultTransaction`](internal/storetest/store_test.go)）。
このリポジトリでは `SkipDefaultTransaction: true` を設定して、ほかのライブラリと同じ1回にそろえています。

### 3. マイグレーション：テーブルの形の変更をどう管理するか

このリポジトリでは比較の条件をそろえるため、4つとも [db/schema.sql](db/schema.sql) の同じテーブルを使っています。各ライブラリのマイグレーションの考え方は次のとおりです。

| ライブラリ | テーブルの形の正しい情報はどこにあるか | マイグレーションの方法 |
| --- | --- | --- |
| sqlc | SQLファイル | sqlc 自体にはない。golang-migrate、goose、Atlas などの別のツールで管理し、sqlc はそのSQLファイルを読む |
| GORM | Goの構造体 | `AutoMigrate` で、足りないテーブルや列を追加する。列の削除はしない |
| ent | Goのスキーマ（`ent/schema`） | `client.Schema.Create` で自動で合わせるか、Atlas で差分のSQLファイルを作って管理する |
| Bun | Goの構造体またはSQLファイル | `migrate` パッケージで、GoかSQLのマイグレーションファイルを順番に実行する |

ent のスキーマは既存のテーブルに合わせて書いています（[internal/entstore/ent/schema](internal/entstore/ent/schema/schema.go)）。
既存のDBに後から ORM を入れるときは、テーブル名・列名・中間テーブル名をライブラリの命名規則に合わせる作業が必要になります。

### 4. 速さとメモリ

1回の処理にかかった時間です。6回ずつ測った中央値と、ばらつきの幅（±）を載せています。

| 処理 | sqlc | GORM | ent | Bun（SimpleProtocol） | Bun（pgx初期設定） |
| --- | ---: | ---: | ---: | ---: | ---: |
| `GetUser` | **76µs** ±4% | 100µs ±12% | 88µs ±7% | 110µs ±8% | 77µs ±2% |
| `CreateUser` | **173µs** ±7% | 196µs ±7% | 210µs ±7% | 242µs ±11% | 429µs ±15% |
| `BulkCreateUsers`（100件） | **1.20ms** ±8% | 1.43ms ±6% | 1.64ms ±3% | 2.06ms ±7% | 2.29ms ±7% |
| `CreatePostWithTags`（タグ3つ） | 1.27ms ±12% | 1.47ms ±10% | 1.39ms ±5% | 1.49ms ±10% | 1.36ms ±5% |
| `ListRecentPosts`（50件） | **570µs** ±15% | 1.22ms ±18% | 869µs ±14% | 1.47ms ±9% | 730µs ±24% |

1回の処理でGoが確保したメモリです。少ないほど、GC（使い終わったメモリの片付け）の負担が軽くなります。

| 処理 | sqlc | GORM | ent | Bun（SimpleProtocol） |
| --- | ---: | ---: | ---: | ---: |
| `GetUser` | **1.2KiB** | 5.3KiB | 4.1KiB | 6.1KiB |
| `BulkCreateUsers`（100件） | 97KiB | 119KiB | 261KiB | **43KiB** |
| `CreatePostWithTags` | **5.9KiB** | 32KiB | 19KiB | 39KiB |
| `ListRecentPosts`（50件） | **70KiB** | 191KiB | 89KiB | 81KiB |

結果から言えることは次の3つです。

- sqlc は全体的に速く、メモリも少ない。 生成されたコードがSQLを送って結果を構造体に入れるだけなので、ライブラリの処理が少ないからです。
- 一覧の取得では、SQLの回数がそのまま時間に出る。 SQLが2回の sqlc（570µs）と4回の GORM（1.22ms）で、約2倍の差がありました。
- `CreatePostWithTags` は差がほぼない。 どれも1.27〜1.49msで、ばらつきの幅（±5〜12%）と重なります。SQLを7回送る処理なので、時間のほとんどをDBとのやり取りが占めています。

ent は `BulkCreateUsers` でメモリを一番多く使いました（261KiB、ほかの2〜6倍）。1件ごとに `UserCreate` というビルダーのオブジェクトを作る書き方だからです。

#### ベンチマークの落とし穴：Bun はドライバの設定で結果が大きく変わる

最初に計測したとき、Bun の `CreateUser` だけがほかの2倍以上遅くなりました（429µs）。原因を調べると、Bun のせいではなくドライバ（pgx）の設定との組み合わせでした。

- pgx は初期設定で、SQLの文字列ごとに「準備済みステートメント」を作ってキャッシュします。同じ文字列のSQLが来たら、作ってあるものを使い回します。
- sqlc、GORM、ent は値を `$1` のような記号にしてSQLと別に送ります。値が変わってもSQLの文字列は同じなので、キャッシュが効きます。
- Bun は値をSQLの文字列に埋め込んで送ります。メールアドレスが毎回違う INSERT は毎回別の文字列になり、ステートメントを毎回作り直すことになります。

キャッシュを使わない `QueryExecModeSimpleProtocol` に切り替えると、Bun の `CreateUser` は 429µs から 242µs になりました。
一方で、同じ値で繰り返し読む `GetUser` と `ListRecentPosts` は遅くなりました（77µs → 110µs、730µs → 1.47ms）。読み込みは値が毎回同じなので、キャッシュが効いていたからです。

Bun を pgx と組み合わせるときは、書き込みと読み込みのどちらが多いかで設定を選ぶ必要があります。このリポジトリのテストでは SimpleProtocol を使い、ベンチマークには両方の結果を載せました。

#### 計測の条件と注意

- 環境：4コアの Intel Xeon 2.10GHz、Go 1.25.0、PostgreSQL 16.15（同じマシンで動かした）
- 各ベンチマークを6回ずつ、4つのライブラリを交互に実行しました（`-count 6`）。表の値は [benchstat](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat) で出した中央値です。生の結果は [bench/result.txt](bench/result.txt) にあります。
- 処理の途中でエラーが出たら `b.Fatal` で止めます。`ListRecentPosts` では、返ってきた件数が50件かも毎回確かめています。
- DBが同じマシンにあるので、通信の待ち時間はほぼありません。実際のサーバーのようにDBが別のマシンにあると、SQL1回ごとに数百µs〜数msの待ち時間が加わります。その場合、ライブラリごとの処理時間の差（数十µs）よりも、SQLの回数の差のほうが大きく効きます。

## 動かし方

Docker と Go 1.25 以上が必要です。

```sh
make up      # PostgreSQL を起動する
make test    # テストを実行する（SQLの回数がログに出る）
make bench   # ベンチマークを実行して bench/result.txt に保存する（3分ほどかかる）
make down    # PostgreSQL を止める
```

`make generate` を実行すると、sqlc と ent のコードを作り直します。`query.sql` や `ent/schema` を変えたときに使います。

別のDBにつなぐときは、環境変数 `DATABASE_URL` に接続先を入れてください。

## ディレクトリ構成

```text
.
├── docs/cheatsheet.md          4つのライブラリの書き方早見表
├── db/schema.sql               4つで共通のテーブル定義
├── sqlc.yaml                   sqlc の設定
└── internal/
    ├── model/                  共通の型と Store インターフェース
    ├── dbtest/                 テスト用のDB接続（SQLを数える仕組み付き）
    ├── sqlcstore/              sqlc での実装（query.sql と生成されたコード）
    ├── gormstore/              GORM での実装
    ├── entstore/               ent での実装（ent/schema と生成されたコード）
    ├── bunstore/               Bun での実装
    └── storetest/              4つ共通のテストとベンチマーク
```
