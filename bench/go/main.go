// The same work as ../speed.bx, with HashiCorp's own library for Go.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/vault/api"
)

func report(what string, started time.Time, count int, answer int) {
	us := float64(time.Since(started).Nanoseconds()) / float64(count) / 1000
	fmt.Printf("%s|Go|%.4f|%d\n", what, us, answer)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type login struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
}

// The library gives a map: into a type it goes by way of JSON again.
func portOf(kv *api.KVv2) int {
	s := must(kv.Get(context.Background(), "shop/db"))
	var l login
	if err := json.Unmarshal(must(json.Marshal(s.Data)), &l); err != nil {
		panic(err)
	}
	return l.Port
}

func main() {
	ctx := context.Background()
	config := api.DefaultConfig()
	config.Address = "http://127.0.0.1:" + os.Getenv("BENCH_PORT")
	client := must(api.NewClient(config))
	client.SetToken("hvs.bench")
	kv := client.KVv2("secret")
	portOf(kv)

	at, n := time.Now(), 0
	for range 10_000 {
		n += portOf(kv)
	}
	report("read a secret into a type", at, 10_000, n)

	data := map[string]any{"user": "shop", "password": "correct horse battery staple", "host": "db.example.qc.ca", "port": 5432}
	at, n = time.Now(), 0
	for range 10_000 {
		n += must(kv.Put(ctx, "shop/db", data)).VersionMetadata.Version
	}
	report("write a secret", at, 10_000, n)

	at, n = time.Now(), 0
	for range 10_000 {
		_, err := kv.Get(ctx, "gone")
		if errors.Is(err, api.ErrSecretNotFound) {
			n++
		}
	}
	report("a secret that isn't there", at, 10_000, n)

	var wg sync.WaitGroup
	var all atomic.Int64
	at = time.Now()
	for range 32 {
		wg.Go(func() {
			for range 2_000 {
				all.Add(int64(portOf(kv)))
			}
		})
	}
	wg.Wait()
	report("read a secret, 32 at a time", at, 64_000, int(all.Load()))

	at, n = time.Now(), 0
	for range 500 {
		s := must(client.Logical().ListWithContext(ctx, "secret/metadata/menus"))
		n += len(s.Data["keys"].([]any))
	}
	report("a list of 1,000 names", at, 500, n)

	cards := make([][]byte, 1000)
	for i := range cards {
		cards[i] = fmt.Appendf(nil, "4111 1111 1111 %04d and what goes with it", i)
	}
	at, n = time.Now(), 0
	for range 200 {
		batch := make([]map[string]any, len(cards))
		for i, c := range cards {
			batch[i] = map[string]any{"plaintext": base64.StdEncoding.EncodeToString(c)}
		}
		s := must(client.Logical().WriteWithContext(ctx, "transit/encrypt/cards", map[string]any{"batch_input": batch}))
		for _, r := range s.Data["batch_results"].([]any) {
			n += len(r.(map[string]any)["ciphertext"].(string))
		}
	}
	report("encrypt 1,000 texts in one call", at, 200, n)
}
