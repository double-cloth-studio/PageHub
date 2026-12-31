package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/certmagic"
	"github.com/mholt/acmez/v3/acme"
	"github.com/miekg/dns"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 用插件真实的 HTTP 编解码和记录选择逻辑，拒绝所有未预期的请求。
func TestChallengeDoesNotReplaceExistingTXT(t *testing.T) {
	const txt = "_acme-challenge.hub"
	challenge := acme.Challenge{Identifier: acme.Identifier{Type: "dns", Value: "hub.example.org"}, KeyAuthorization: "mock-authorization"}
	value := challenge.DNS01KeyAuthorization()
	cfRecord := `{"id":"42","type":"TXT","name":"_acme-challenge.hub.example.org","content":"` + value + `","ttl":120}`
	// 只在回环模拟区域发现和 TXT 传播，第一次检查时仍只能看到原有记录。
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int32
	resolver := dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		msg := new(dns.Msg).SetReply(r)
		q := r.Question[0]
		header := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET}
		switch {
		case q.Qtype == dns.TypeSOA && q.Name == "example.org.":
			msg.Answer = []dns.RR{&dns.SOA{Hdr: header, Ns: "ns.example.org.", Mbox: "admin.example.org."}}
		case q.Qtype == dns.TypeTXT && q.Name == challenge.DNS01TXTRecordName()+".":
			msg.Answer = []dns.RR{&dns.TXT{Hdr: header, Txt: []string{"keep"}}}
			if queries.Add(1) > 2 {
				msg.Answer = append(msg.Answer, &dns.TXT{Hdr: header, Txt: []string{value}})
			}
		}
		_ = w.WriteMsg(msg)
	})}
	go resolver.ActivateAndServe()
	defer resolver.Shutdown()
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	for provider, credentials := range map[string]string{
		"alidns":       `{"access_key_id":"mock-id","access_key_secret":"mock-secret"}`,
		"tencentcloud": `{"SecretId":"mock-id","SecretKey":"mock-secret"}`,
		"cloudflare":   `{"api_token":"mock-token"}`,
	} {
		t.Run(provider, func(t *testing.T) {
			created, deleted := 0, 0
			http.DefaultClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme != "https" {
					t.Fatal("未使用 HTTPS")
				}
				var result string
				switch provider {
				case "alidns":
					if err := r.ParseForm(); err != nil {
						t.Fatal(err)
					}
					switch r.Header.Get("X-Acs-Action") {
					case "DescribeDomains":
						result = `{"Domains":{"Domain":[{"DomainName":"example.org"}]}}`
					case "AddDomainRecord":
						if r.FormValue("RR") != txt || r.FormValue("Type") != "TXT" || r.FormValue("Value") != value {
							t.Fatal("意外写入")
						}
						created++
						result = `{"RecordId":"42"}`
					case "DeleteDomainRecord":
						if r.FormValue("RecordId") != "42" {
							t.Fatal("删除目标错误")
						}
						deleted++
						result = `{"RecordId":"42"}`
					}
				case "tencentcloud":
					var v map[string]any
					if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
						t.Fatal(err)
					}
					switch r.Header.Get("X-TC-Action") {
					case "CreateRecord":
						if v["SubDomain"] != txt || v["RecordType"] != "TXT" || v["Value"] != value {
							t.Fatal("意外写入")
						}
						created++
						result = `{"Response":{"RecordId":42}}`
					case "DescribeRecordList":
						result = `{"Response":{"RecordList":[{"RecordId":7,"Type":"TXT","Name":"_acme-challenge.hub","Value":"keep"},{"RecordId":42,"Type":"TXT","Name":"_acme-challenge.hub","Value":"` + value + `"}]}}`
					case "DeleteRecord":
						if v["RecordId"] != float64(42) {
							t.Fatal("删除目标错误")
						}
						deleted++
						result = `{"Response":{"RecordId":42}}`
					}
				case "cloudflare":
					switch {
					case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/zones"):
						result = `{"result":[{"name":"example.org","id":"zone"}]}`
					case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/dns_records"):
						var item struct{ Name, Type, Content string }
						if json.NewDecoder(r.Body).Decode(&item) != nil || item.Name != txt || item.Type != "TXT" || strings.Trim(item.Content, "\"") != value {
							t.Fatal("意外写入")
						}
						created++
						result = `{"result":` + cfRecord + "}"
					case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/dns_records"):
						result = `{"result":[{"id":"7","type":"TXT","name":"_acme-challenge.hub.example.org","content":"test-challenge-keep"},` + cfRecord + "]}"
					case r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/dns_records/42"):
						deleted++
						result = `{"result":` + cfRecord + "}"
					}
				}
				if result == "" {
					t.Fatal("意外的提供商请求", r.Method, r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
			})}
			info, err := caddy.GetModule("dns.providers." + provider)
			if err != nil {
				t.Fatal(err)
			}
			module := info.New()
			if err = json.Unmarshal([]byte(credentials), module); err != nil {
				t.Fatal(err)
			}
			solver := certmagic.DNS01Solver{DNSManager: certmagic.DNSManager{
				DNSProvider:        module.(certmagic.DNSProvider),
				Resolvers:          []string{conn.LocalAddr().String()},
				PropagationTimeout: 8 * time.Second,
			}}
			if err = solver.Present(t.Context(), challenge); err != nil {
				t.Fatal(err)
			}
			if err = solver.Wait(t.Context(), challenge); err != nil {
				t.Fatal(err)
			}
			if err = solver.CleanUp(t.Context(), challenge); err != nil {
				t.Fatal(err)
			}
			if created != 1 || deleted != 1 {
				t.Fatalf("创建 %d 删除 %d", created, deleted)
			}
		})
	}
}
