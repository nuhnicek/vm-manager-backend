package classes

import (
	"context"
	"crypto/rand"
	"encoding/csv"
	"fmt"
	"io"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"vm-manager-backend/types"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MaxImportRows bounds one CSV import.
const MaxImportRows = 500

// Row is one parsed roster line.
type Row struct {
	Line     int
	Email    string
	Password string // optional; generated when empty
}

// RowError is a line that could not be used.
type RowError struct {
	Line   int    `json:"line"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

// ParseRoster reads a roster: one student per line, "email" or "email,password".
// Comma, semicolon or tab separated; an optional header row naming an "email"/"e-mail"
// column is detected; extra columns are ignored. Emails are lower-cased and duplicates
// reported.
func ParseRoster(text string) ([]Row, []RowError) {
	text = strings.TrimPrefix(text, "\ufeff") // Excel BOM
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = detectDelimiter(text)
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	r.LazyQuotes = true

	var rows []Row
	var errs []RowError
	seen := map[string]int{}
	emailCol, passCol := 0, 1
	line := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			errs = append(errs, RowError{Line: line, Reason: "unreadable line"})
			continue
		}
		if len(rec) == 0 || strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		if line == 1 && isHeader(rec) {
			emailCol, passCol = headerColumns(rec)
			continue
		}
		email := strings.ToLower(strings.TrimSpace(field(rec, emailCol)))
		pass := strings.TrimSpace(field(rec, passCol))
		if addr, perr := mail.ParseAddress(email); perr != nil || addr.Address != email {
			errs = append(errs, RowError{Line: line, Value: truncate(email), Reason: "not a valid e-mail address"})
			continue
		}
		if prev, dup := seen[email]; dup {
			errs = append(errs, RowError{Line: line, Value: email, Reason: fmt.Sprintf("duplicate of line %d", prev)})
			continue
		}
		if pass != "" && len(pass) < 8 {
			errs = append(errs, RowError{Line: line, Value: email, Reason: "password shorter than 8 characters"})
			continue
		}
		if len(rows) >= MaxImportRows {
			errs = append(errs, RowError{Line: line, Value: email, Reason: fmt.Sprintf("more than %d students in one import", MaxImportRows)})
			break
		}
		seen[email] = line
		rows = append(rows, Row{Line: line, Email: email, Password: pass})
	}
	return rows, errs
}

func detectDelimiter(text string) rune {
	first := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		first = text[:i]
	}
	switch {
	case strings.Contains(first, ";"):
		return ';'
	case strings.Contains(first, "\t"):
		return '\t'
	}
	return ','
}

var headerWord = regexp.MustCompile(`(?i)^(e-?mail|email address|mail|login|user(name)?|heslo|password)$`)

func isHeader(rec []string) bool {
	for _, f := range rec {
		if headerWord.MatchString(strings.TrimSpace(f)) {
			return true
		}
	}
	return false
}

func headerColumns(rec []string) (emailCol, passCol int) {
	emailCol, passCol = 0, -1
	for i, f := range rec {
		f = strings.ToLower(strings.TrimSpace(f))
		switch {
		case strings.Contains(f, "mail") || f == "login" || strings.HasPrefix(f, "user"):
			emailCol = i
		case f == "heslo" || f == "password":
			passCol = i
		}
	}
	return
}

func field(rec []string, i int) string {
	if i < 0 || i >= len(rec) {
		return ""
	}
	return rec[i]
}

func truncate(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}

// passwordAlphabet avoids characters that are easy to confuse when read aloud or printed.
const passwordAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"

// GeneratePassword returns a random 12-character password.
func GeneratePassword() (string, error) {
	b := make([]byte, 12)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = passwordAlphabet[n.Int64()]
	}
	return string(b), nil
}

// CreatedAccount is a new account and its initial password (shown to the teacher once).
type CreatedAccount struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type ImportResult struct {
	Created []CreatedAccount `json:"created"` // new accounts, with their initial passwords
	Added   []string         `json:"added"`   // existing accounts added to the class
	Already []string         `json:"already"` // already members
	Errors  []RowError       `json:"errors"`  // lines that were skipped
}

// CreateAccountFunc creates a student account and returns its UUID.
type CreateAccountFunc func(email, password string) (string, error)

// Import adds a roster to a class, creating accounts that don't exist yet.
func Import(ctx context.Context, conn types.Conn, classID, text string, createAccount CreateAccountFunc) (*ImportResult, error) {
	class, err := Get(ctx, conn, classID)
	if err != nil {
		return nil, err
	}
	rows, rowErrs := ParseRoster(text)
	res := &ImportResult{Created: []CreatedAccount{}, Added: []string{}, Already: []string{}, Errors: rowErrs}
	if res.Errors == nil {
		res.Errors = []RowError{}
	}
	members := map[string]bool{}
	for _, u := range class.StudentUUIDs {
		members[u] = true
	}
	users := conn.Mongo.Database("lab411").Collection("users")

	var toAdd []string
	for _, row := range rows {
		var existing struct {
			UUID string `bson:"uuid"`
		}
		err := users.FindOne(ctx, bson.M{"email": bson.M{"$regex": "^" + regexp.QuoteMeta(row.Email) + "$", "$options": "i"}}).Decode(&existing)
		switch {
		case err == nil && members[existing.UUID]:
			res.Already = append(res.Already, row.Email)
		case err == nil:
			toAdd = append(toAdd, existing.UUID)
			members[existing.UUID] = true
			res.Added = append(res.Added, row.Email)
		default:
			pass := row.Password
			if pass == "" {
				if pass, err = GeneratePassword(); err != nil {
					return nil, err
				}
			}
			newUUID, cerr := createAccount(row.Email, pass)
			if cerr != nil {
				res.Errors = append(res.Errors, RowError{Line: row.Line, Value: row.Email, Reason: cerr.Error()})
				continue
			}
			toAdd = append(toAdd, newUUID)
			members[newUUID] = true
			res.Created = append(res.Created, CreatedAccount{Email: row.Email, Password: pass})
		}
	}
	if len(toAdd) > 0 {
		if _, err := coll(conn).UpdateOne(ctx, bson.M{"id": classID},
			bson.M{"$addToSet": bson.M{"student_uuids": bson.M{"$each": toAdd}}}); err != nil {
			return nil, err
		}
	}
	return res, nil
}
