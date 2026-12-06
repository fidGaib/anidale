package user

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nbutton23/zxcvbn-go"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"

	"anidale/internal/platform/apperr"
)

// Длина пароля в символах, а не байтах.
const (
	PasswordMin = 10
	PasswordMax = 128
)

// Параметры OWASP для Argon2id: 19 МиБ памяти, 2 прохода, один поток — как у Node-сервера.
const (
	argonMemory  = 19456
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

// 10 000 самых частых паролей (SecLists).
//
//go:embed common-passwords.txt
var commonPasswordsText string

var commonPasswords = func() map[string]struct{} {
	set := make(map[string]struct{}, 10000)
	for _, line := range strings.Split(commonPasswordsText, "\n") {
		if line = strings.ToLower(strings.TrimSpace(line)); line != "" {
			set[line] = struct{}{}
		}
	}
	return set
}()

type passwords struct{ pepper string }

func (p passwords) peppered(password string) []byte { return []byte(password + p.pepper) }

// Hash — Argon2id в формате PHC: $argon2id$v=19$m=…,t=…,p=…$соль$хеш (как у @node-rs/argon2).
func (p passwords) Hash(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey(p.peppered(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// Verify понимает и Argon2id, и старые bcrypt-хеши (их заменяем при следующем входе).
func (p passwords) Verify(password, stored string) bool {
	// Аккаунт из соцсети без пароля: войти паролем нельзя
	if stored == "" || password == "" {
		return false
	}
	if !strings.HasPrefix(stored, "$argon2") {
		return bcrypt.CompareHashAndPassword([]byte(stored), p.peppered(password)) == nil
	}
	parts := strings.Split(stored, "$")
	// ["", "argon2id", "v=19", "m=…,t=…,p=…", соль, хеш]
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey(p.peppered(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func (passwords) NeedsRehash(stored string) bool { return !strings.HasPrefix(stored, "$argon2id$") }

// normalize оставляет только буквы и цифры в нижнем регистре: для сравнения с логином и почтой.
func normalize(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// looksLikeLogin — пароль повторяет логин или почту (bot#12345678 сравниваем и без префикса).
func looksLikeLogin(password string, values ...string) bool {
	pass := normalize(password)
	if utf8.RuneCountInString(pass) < 4 {
		return false
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		for _, part := range []string{value, strings.TrimPrefix(strings.ToLower(value), "bot#")} {
			v := normalize(part)
			if utf8.RuneCountInString(v) < 4 {
				continue
			}
			if strings.Contains(pass, v) || strings.Contains(v, pass) {
				return true
			}
		}
	}
	return false
}

// AssertStrong — политика паролей: длина, не из списка популярных, не похож на логин, не слишком простой.
func AssertStrong(password, email, login string) error {
	length := utf8.RuneCountInString(password)
	if length < PasswordMin {
		return apperr.New(fmt.Sprintf("Пароль должен быть не короче %d символов", PasswordMin))
	}
	if length > PasswordMax {
		return apperr.New(fmt.Sprintf("Пароль должен быть не длиннее %d символов", PasswordMax))
	}
	if _, common := commonPasswords[strings.ToLower(strings.TrimSpace(password))]; common {
		return apperr.New("Этот пароль слишком популярен. Придумайте другой")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	emailLocal, _, _ := strings.Cut(email, "@")
	if looksLikeLogin(password, login, email, emailLocal) {
		return apperr.New("Пароль не должен повторять логин или адрес почты")
	}
	// zxcvbn: оценки 0–1 — заведомо ненадёжные пароли
	if zxcvbn.PasswordStrength(password, []string{login, email, emailLocal}).Score < 2 {
		return apperr.New("Пароль слишком простой. Придумайте более надёжный: длиннее, с несколькими словами или символами")
	}
	return nil
}
