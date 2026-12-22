package domain

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// dynamicVariables are the names the app answers itself, with a new value each time one is written. The
// dollar sign keeps them apart from what a person can name.
var dynamicVariables = map[string]func() string{
	"$guid":         uuid.NewString,
	"$randomUUID":   uuid.NewString,
	"$timestamp":    func() string { return strconv.FormatInt(time.Now().Unix(), 10) },
	"$isoTimestamp": func() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") },
	"$randomInt":    randomInt,
}

func randomInt() string {
	number, err := rand.Int(rand.Reader, big.NewInt(1001))
	if err != nil {
		return "0"
	}
	return number.String()
}

// IsDynamicVariable says whether the app answers a name itself.
func IsDynamicVariable(name string) bool { return dynamicVariables[name] != nil }

// IsVariableReference is a name that may stand in braces: a variable's, or one with the dollar sign of
// those the app answers itself.
func IsVariableReference(name string) bool {
	bare, _ := strings.CutPrefix(name, "$")
	return IsVariableName(bare)
}

// The leading backslash is matched so that an escaped `\{{$guid}}` is passed over.
var dynamicReference = regexp.MustCompile(`\\?\{\{\s*(\$[A-Za-z]+)\s*\}\}`)

// DrawDynamic writes a value for every dynamic variable of a text, one for each occurrence.
func DrawDynamic(text string) string {
	if !strings.Contains(text, "$") {
		return text
	}
	return dynamicReference.ReplaceAllStringFunc(text, func(match string) string {
		draw := dynamicVariables[dynamicReference.FindStringSubmatch(match)[1]]
		if draw == nil || match[0] == '\\' {
			return match
		}
		return draw()
	})
}

func drawRows(rows []Row) []Row {
	out := slices.Clone(rows)
	for i := range out {
		out[i].Name, out[i].Value = DrawDynamic(out[i].Name), DrawDynamic(out[i].Value)
	}
	return out
}

// DrawDynamic is the authorization with its dynamic variables drawn.
func (a Auth) DrawDynamic() Auth {
	fields := make(map[string]string, len(a.Fields))
	for key, value := range a.Fields {
		fields[key] = DrawDynamic(value)
	}
	return Auth{Type: a.Type, Fields: fields}
}

// DrawDynamic is the draft with its dynamic variables drawn, so that what is sent, what scripts see and
// what is written down hold the same values.
func (d Draft) DrawDynamic() Draft {
	d.URL, d.Body = DrawDynamic(d.URL), DrawDynamic(d.Body)
	d.Headers, d.PathParams = drawRows(d.Headers), drawRows(d.PathParams)
	d.Form = slices.Clone(d.Form)
	for i := range d.Form {
		d.Form[i].Name, d.Form[i].Value = DrawDynamic(d.Form[i].Name), DrawDynamic(d.Form[i].Value)
	}
	if d.Options != nil {
		options := *d.Options
		options.Variables = DrawDynamic(options.Variables)
		d.Options = &options
	}
	d.Auth = d.Auth.DrawDynamic()
	return d
}
