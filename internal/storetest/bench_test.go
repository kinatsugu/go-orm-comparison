package storetest

import (
	"context"
	"fmt"
	"testing"

	"github.com/kinatsugu/go-orm-comparison/internal/model"
)

// ベンチマークの読み方
//   ns/op     1回の処理にかかった時間（ナノ秒）。小さいほど速い
//   B/op      1回の処理でGoが確保したメモリ（バイト）。小さいほどGC（メモリの掃除）の負担が軽い
//   allocs/op 1回の処理でメモリを確保した回数
//
// どの実装も同じPC・同じDB・同じドライバ（pgx）で動かします。
// 処理の途中でエラーが出たら b.Fatal で止めるので、失敗した処理の時間は結果に混ざりません。

func BenchmarkGetUser(b *testing.B) {
	for _, im := range benchImpls() {
		b.Run(im.name, func(b *testing.B) {
			s, _, _ := setup(b, im)
			u := mustCreateUser(b, s, "bench")
			ctx := context.Background()
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.GetUser(ctx, u.ID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCreateUser(b *testing.B) {
	for _, im := range benchImpls() {
		b.Run(im.name, func(b *testing.B) {
			s, _, _ := setup(b, im)
			ctx := context.Background()
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				i++
				u := model.NewUser{Name: "bench", Email: fmt.Sprintf("bench%d@example.com", i)}
				if _, err := s.CreateUser(ctx, u); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBulkCreateUsers100(b *testing.B) {
	for _, im := range benchImpls() {
		b.Run(im.name, func(b *testing.B) {
			s, _, _ := setup(b, im)
			ctx := context.Background()
			batch := 0
			b.ReportAllocs()
			for b.Loop() {
				batch++
				users := make([]model.NewUser, 100)
				for i := range users {
					users[i] = model.NewUser{Name: "bench", Email: fmt.Sprintf("b%d-%d@example.com", batch, i)}
				}
				if err := s.BulkCreateUsers(ctx, users); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCreatePostWithTags(b *testing.B) {
	for _, im := range benchImpls() {
		b.Run(im.name, func(b *testing.B) {
			s, _, _ := setup(b, im)
			u := mustCreateUser(b, s, "bench")
			ctx := context.Background()
			tags := []string{"go", "sql", "orm"}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.CreatePostWithTags(ctx, u.ID, "title", "body", tags); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkListRecentPosts50 は、200件の記事から新しい50件を、書いた人とタグ付きで取ります。
func BenchmarkListRecentPosts50(b *testing.B) {
	for _, im := range benchImpls() {
		b.Run(im.name, func(b *testing.B) {
			s, _, _ := setup(b, im)
			seed(b, s, 10, 20)
			ctx := context.Background()
			b.ReportAllocs()
			for b.Loop() {
				posts, err := s.ListRecentPosts(ctx, 50)
				if err != nil {
					b.Fatal(err)
				}
				if len(posts) != 50 {
					b.Fatalf("50件のはずが %d件", len(posts))
				}
			}
		})
	}
}

// benchImpls は、4つの実装に「pgx の初期設定のままの Bun」を加えたものです。
// 設定ひとつで結果がどれだけ変わるかを見せるために入れています。
func benchImpls() []impl {
	return append(impls[:len(impls):len(impls)], bunDefaultMode)
}
