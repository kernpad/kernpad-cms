package main

import (
	"database/sql"
	"fmt"
	"os"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	driver, dsn := os.Args[1], os.Args[2]
	db, err := sql.Open(driver, dsn)
	if err != nil {
		panic(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM kp_content WHERE status='published' AND deleted_at IS NULL`).Scan(&n); err != nil {
		fmt.Println("count published:", err)
	} else {
		fmt.Println("published:", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM kp_search_index`).Scan(&n); err != nil {
		fmt.Println("count index:", err)
	} else {
		fmt.Println("index rows:", n)
	}
	var id, tokens string
	err = db.QueryRow(`SELECT content_id, tokens FROM kp_search_index LIMIT 1`).Scan(&id, &tokens)
	if err != nil {
		fmt.Println("sample:", err)
	} else {
		if len(tokens) > 200 {
			tokens = tokens[:200]
		}
		fmt.Printf("sample id=%s tokens=%q\n", id, tokens)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM kp_search_index si JOIN kp_content c ON c.id=si.content_id WHERE si.tokens LIKE '% kernpad %' AND c.status='published' AND c.deleted_at IS NULL`).Scan(&n); err != nil {
		fmt.Println("like count:", err)
	} else {
		fmt.Println("like kernpad:", n)
	}
}
