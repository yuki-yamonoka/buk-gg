// Command devwhitelist serves the real proxy whitelist endpoint from an in-memory store,
// for testing the BungeeCord plugin locally without Firestore or Microsoft login.
//
//	PROXY_API_KEY=dev go run ./cmd/devwhitelist -addr 127.0.0.1:18080 \
//	    -java 069a79f4-44e9-4726-a5be-fca90e38aaf5=Notch -xuid 2535428649261934="Cool Gamer"
//
// Local development only; it has no BCC login and must never be deployed.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"strings"
	"time"

	"github.com/fredrikved/buk-gg/backend/common"
	"github.com/fredrikved/buk-gg/backend/microsoft"
	"github.com/fredrikved/buk-gg/backend/minecraft"
	"github.com/gin-gonic/gin"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

type noResolver struct{}

func (noResolver) Resolve(context.Context, string, string, string) (*microsoft.Identity, error) {
	return nil, &microsoft.Error{Code: microsoft.ErrCodeNotConfigured, Message: "dev server has no Microsoft login", Status: 503}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "listen address (keep it on localhost)")
	var javas, xuids multi
	flag.Var(&javas, "java", "uuid=name of a linked Java account (repeatable)")
	flag.Var(&xuids, "xuid", "xuid=gamertag of a linked Bedrock account (repeatable)")
	flag.Parse()
	key := os.Getenv("PROXY_API_KEY")
	if key == "" {
		log.Fatal("set PROXY_API_KEY")
	}

	store := minecraft.NewMemoryStore()
	ctx := context.Background()
	now := time.Now().UTC()
	n := 0
	for _, j := range javas {
		uuid, name, _ := strings.Cut(j, "=")
		n++
		// Fake XUIDs for Java-only seeds; real links always have one.
		xuid := "900000000000000" + string(rune('0'+n%10))
		fu, _ := minecraft.FloodgateUUID(xuid)
		if _, err := store.Link(ctx, "dev-java-"+name, common.MinecraftLink{XUID: xuid, Gamertag: name, FloodgateUUID: fu, FloodgateName: minecraft.FloodgateName(".", name, true), JavaUUID: uuid, JavaName: name, LinkedAt: now, UpdatedAt: now}, 2); err != nil {
			log.Fatal(err)
		}
	}
	for _, x := range xuids {
		xuid, gt, _ := strings.Cut(x, "=")
		fu, err := minecraft.FloodgateUUID(xuid)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := store.Link(ctx, "dev-bedrock-"+gt, common.MinecraftLink{XUID: xuid, Gamertag: gt, FloodgateUUID: fu, FloodgateName: minecraft.FloodgateName(".", gt, true), LinkedAt: now, UpdatedAt: now}, 2); err != nil {
			log.Fatal(err)
		}
	}

	h := minecraft.NewHandlers(noResolver{}, store, minecraft.Config{ProxyAPIKey: key})
	r := gin.Default()
	h.Register(r)
	log.Printf("devwhitelist on %s", *addr)
	log.Fatal(r.Run(*addr))
}
