.PHONY: up down generate test bench

up: ## PostgreSQL を起動する
	docker compose up -d --wait

down: ## PostgreSQL を止める
	docker compose down

generate: ## sqlc と ent のコードを作り直す
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
	go generate ./...

test: ## テストを実行する（SQLの回数も表示する）
	go test ./... -count=1 -v

bench: ## ベンチマークを6回ずつ実行して bench/result.txt に保存する
	go test ./internal/storetest/ -run '^$$' -bench . -count 6 -benchtime 1s | tee bench/result.txt
	go run golang.org/x/perf/cmd/benchstat@latest bench/result.txt
