package minecraft

import (
	"fmt"
	"strconv"
	"strings"
)

// FloodgateUUID returns the UUID Floodgate gives a Bedrock player: new UUID(0, xuid),
// i.e. the XUID as the low 64 bits and zero high bits.
func FloodgateUUID(xuid string) (string, error) {
	n, err := strconv.ParseUint(xuid, 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid xuid %q: %w", xuid, err)
	}
	h := fmt.Sprintf("%016x%016x", uint64(0), n)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

// FloodgateName returns the Java-side name Floodgate shows for a Bedrock gamertag:
// prefix + gamertag, spaces replaced with '_' when replaceSpaces, cut to 16 characters.
// It is display data only; the whitelist works on UUIDs.
func FloodgateName(prefix, gamertag string, replaceSpaces bool) string {
	name := gamertag
	if replaceSpaces {
		name = strings.ReplaceAll(name, " ", "_")
	}
	name = prefix + name
	if r := []rune(name); len(r) > 16 {
		name = string(r[:16])
	}
	return name
}
