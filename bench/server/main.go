// A pretend Vault for the benchmark: the same few answers for everybody. It says its port.
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

func main() {
	var l net.Listener
	var err error
	for port := 26980; port < 26990; port++ {
		if l, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			fmt.Println(port)
			break
		}
	}
	if err != nil {
		panic(err)
	}

	secret := []byte(`{"request_id":"6e4d8a4c-1c5e-6d1a-8c7b-2f5c1c8d9e0f","lease_id":"","renewable":false,"lease_duration":0,"data":{"data":{"user":"shop","password":"correct horse battery staple","host":"db.example.qc.ca","port":5432},"metadata":{"created_time":"2026-12-01T10:00:00.123456789Z","custom_metadata":null,"deletion_time":"","destroyed":false,"version":7}},"wrap_info":null,"warnings":null,"auth":null,"mount_type":"kv"}`)
	written := []byte(`{"request_id":"6e4d8a4c-1c5e-6d1a-8c7b-2f5c1c8d9e0f","lease_id":"","renewable":false,"lease_duration":0,"data":{"created_time":"2026-12-01T10:00:00.123456789Z","custom_metadata":null,"deletion_time":"","destroyed":false,"version":8},"wrap_info":null,"warnings":null,"auth":null}`)
	names := make([]string, 1000)
	for i := range names {
		names[i] = fmt.Sprintf("menu-%04d", i)
	}
	whole := func(data any) map[string]any {
		return map[string]any{
			"request_id": "6e4d8a4c-1c5e-6d1a-8c7b-2f5c1c8d9e0f", "lease_id": "", "renewable": false,
			"lease_duration": 0, "data": data, "wrap_info": nil, "warnings": nil, "auth": nil,
		}
	}
	list, _ := json.Marshal(whole(map[string]any{"keys": names}))

	http.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") == "" {
			w.WriteHeader(400)
			w.Write([]byte(`{"errors":["missing client token"]}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/gone"):
			w.WriteHeader(404)
			w.Write([]byte(`{"errors":[]}`))
		case strings.Contains(r.URL.Path, "/metadata"):
			w.Write(list)
		case strings.Contains(r.URL.Path, "/encrypt/"):
			var ask struct {
				BatchInput []struct {
					Plaintext string `json:"plaintext"`
				} `json:"batch_input"`
			}
			if json.Unmarshal(body, &ask) != nil {
				w.WriteHeader(400)
				return
			}
			out := make([]map[string]any, len(ask.BatchInput))
			for i, b := range ask.BatchInput {
				plain, _ := base64.StdEncoding.DecodeString(b.Plaintext)
				out[i] = map[string]any{"ciphertext": "vault:v1:" + base64.StdEncoding.EncodeToString(plain), "key_version": 1}
			}
			json.NewEncoder(w).Encode(whole(map[string]any{"batch_results": out}))
		case r.Method == "POST" || r.Method == "PUT":
			w.Write(written)
		default:
			w.Write(secret)
		}
	})
	panic(http.Serve(l, nil))
}
