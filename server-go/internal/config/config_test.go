package config

import (
	"slices"
	"strings"
	"testing"
)

func TestDevOriginsOnlyOutsideProduction(t *testing.T) {
	dev := &Config{ClientURL: "https://anidale.test"}
	if !slices.Contains(dev.AllowedOrigins(), "http://localhost:5173") {
		t.Error("при разработке localhost:5173 нужен")
	}
	prod := &Config{ClientURL: "https://anidale.test", Production: true}
	if got := prod.AllowedOrigins(); len(got) != 1 || got[0] != "https://anidale.test" {
		t.Errorf("на проде только адрес сайта, а не %v", got)
	}
}

func TestCheckSecrets(t *testing.T) {
	long := func(c string) string { return strings.Repeat(c, 40) }
	ok := &Config{JWTAccessSecret: long("a"), JWTRefreshSecret: long("b"), PassPepper: long("c")}
	if err := checkSecrets(ok); err != nil {
		t.Errorf("длинные разные секреты должны проходить: %v", err)
	}
	for name, c := range map[string]*Config{
		"короткий":   {JWTAccessSecret: "x", JWTRefreshSecret: long("b"), PassPepper: long("c")},
		"одинаковые": {JWTAccessSecret: long("a"), JWTRefreshSecret: long("a"), PassPepper: long("c")},
		"без перца":  {JWTAccessSecret: long("a"), JWTRefreshSecret: long("b")},
	} {
		if checkSecrets(c) == nil {
			t.Errorf("%s: должно быть отклонено", name)
		}
	}
}
