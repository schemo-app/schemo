package script

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"schemo/internal/domain"
)

// passesAll runs a post-response script and expects every one of its checks to pass.
func passesAll(t *testing.T, in domain.ScriptInput) domain.ScriptRun {
	t.Helper()
	in.Scope, in.Request = domain.ScriptPost, request()
	if in.Response == nil {
		in.Response = answer()
	}
	if in.Variables == nil {
		in.Variables = newFakeVars()
	}
	report := NewEngine().Run(t.Context(), in)
	if !report.OK || len(report.Tests) == 0 {
		t.Fatalf("report = %+v", report)
	}
	for _, check := range report.Tests {
		if !check.Passed {
			t.Errorf("%s: %s", check.Name, check.Error)
		}
	}
	return report
}

func TestChaiWordsReadAsTheyDoInPostman(t *testing.T) {
	for _, words := range []string{
		`expect([]).to.be.an('array')`, `expect({}).to.be.an('object')`, `expect(null).to.be.a('null')`,
		`expect(new Date()).to.be.a('date')`, `expect({id: 1}).to.be.an('object').that.has.property('id')`,
		`expect('abc').to.contain('a')`, `expect([1, {a: 1}]).to.deep.include({a: 1})`,
		`expect({a: [1]}).to.deep.equal({a: [1]})`, `expect({a: 1}).to.not.equal({a: 1})`,
		`expect([1, 2]).to.have.lengthOf(2)`, `expect([1, 2]).to.have.lengthOf.at.least(2)`,
		`expect([1, 2]).to.have.length.above(1)`, `expect(2).to.be.greaterThan(1)`, `expect(1).to.be.lessThan(2)`,
		`expect(2).to.be.at.least(2)`, `expect(2).to.be.at.most(2)`, `expect('a1').to.match(/\d/)`,
		`expect(1).to.be.oneOf([1, 2])`, `expect(null).to.be.null`, `expect(undefined).to.be.undefined`,
		`expect([]).to.be.empty`, `expect(0).to.exist`, `expect(1).to.not.be.empty`,
		`expect({a: 1, b: 2}).to.have.keys('a', 'b')`, `expect({a: 1, b: 2}).to.include.keys(['a'])`,
		`expect({a: 1}).to.not.have.property('a', 2)`, `expect({a: 'xy'}).to.have.property('a').with.lengthOf(2)`,
		`response.to.have.status(200)`, `response.to.have.status('OK')`, `response.to.not.have.status(404)`,
		`response.to.have.header('content-type')`, `response.to.have.header('Content-Type', 'application/vnd.api+json')`,
		`response.to.not.have.header('X-None')`, `response.to.have.jsonBody()`,
		`response.to.have.jsonBody({data: {type: 'users', id: '1'}})`, `response.to.have.jsonBody('data.id', '1')`,
		`response.to.be.ok`, `response.to.be.success`, `response.to.not.be.error`,
		`expect(pm.response).to.have.status(200)`,
	} {
		passesAll(t, domain.ScriptInput{Source: "pm.test('passes', () => { pm." + words + "; });"})
	}
	for words, message := range map[string]string{
		`expect([]).to.be.an('object')`:                   "expected object, got array",
		`expect({a: 1}).to.deep.equal({a: 2})`:            `expected {"a":2}, got {"a":1}`,
		`expect([1]).to.have.lengthOf(2)`:                 "length 1, expected 2",
		`expect([1]).to.have.length.above(1)`:             "1 not above 1",
		`response.to.have.status(404)`:                    "expected status 404, got 200",
		`response.to.have.header('X-None')`:               "expected header X-None, got none",
		`response.to.have.jsonBody('data.id', '2')`:       "expected JSON body with data.id = 2, got 1",
		`response.to.be.notFound`:                         "expected notFound",
		`expect({a: 'x'}).to.have.property('a').equal(1)`: "expected 1, got x",
	} {
		report, _, _ := run(t, domain.ScriptPost, "pm.test('fails', () => { pm."+words+"; });")
		if len(report.Tests) != 1 || report.Tests[0].Passed || !strings.Contains(report.Tests[0].Error, message) {
			t.Errorf("%s: tests = %+v %s, want %q", words, report.Tests, report.Error, message)
		}
	}
}

// The digests are the published ones of RFC 1321, RFC 3174, FIPS 180 and RFC 4231.
func TestCryptoJSHashesAsItDoesInPostman(t *testing.T) {
	passesAll(t, domain.ScriptInput{Source: `
		const hex = (value) => value.toString();
		pm.test('hashes', () => {
			pm.expect(hex(CryptoJS.MD5('abc'))).to.equal('900150983cd24fb0d6963f7d28e17f72');
			pm.expect(hex(CryptoJS.SHA1('abc'))).to.equal('a9993e364706816aba3e25717850c26c9cd0d89d');
			pm.expect(hex(CryptoJS.SHA256('abc'))).to.equal('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
			pm.expect(hex(CryptoJS.SHA512('abc'))).to.match(/^ddaf35a193617abacc417349ae204131/);
		});
		pm.test('keyed', () => {
			const mac = CryptoJS.HmacSHA256('what do ya want for nothing?', 'Jefe');
			pm.expect(hex(mac)).to.equal('5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843');
			pm.expect(mac.toString(CryptoJS.enc.Base64)).to.equal('W9zBRr9gdU5qBCQmCJV1x1oAPwidJzmDnexYuWTsOEM=');
			pm.expect(CryptoJS.enc.Base64.stringify(mac)).to.equal(mac.toString(CryptoJS.enc.Base64));
			// A derived key is bytes and not their spelling, as a signature like AWS's chains them.
			pm.expect(hex(CryptoJS.HmacSHA256('x', CryptoJS.enc.Hex.parse('4a656665')))).to.equal(hex(CryptoJS.HmacSHA256('x', 'Jefe')));
			pm.expect(mac.words[0]).to.equal(0x5bdcc146);
			pm.expect(mac.sigBytes).to.equal(32);
		});
		pm.test('encodings', () => {
			pm.expect(CryptoJS.enc.Base64.stringify(CryptoJS.enc.Utf8.parse('é€'))).to.equal('w6nigqw=');
			pm.expect(CryptoJS.enc.Utf8.stringify(CryptoJS.enc.Base64.parse('w6nigqw='))).to.equal('é€');
			pm.expect(btoa('user:p\u00e9')).to.equal('dXNlcjpw6Q==');
			pm.expect(atob('dXNlcjpw6Q')).to.equal('user:p\u00e9');
			pm.expect(require('crypto-js')).to.equal(CryptoJS);
		});`})
}

func TestAScriptReadsWhereItRuns(t *testing.T) {
	vars := newFakeVars().with(domain.ScopeEnvironment, "gone", "1").with(domain.ScopeGlobals, "gone", "2")
	passesAll(t, domain.ScriptInput{
		Name: "List users", NodeID: "node-1", Variables: vars,
		Tools: domain.ScriptTools{
			Fill: func(_ context.Context, text string) (string, error) {
				return strings.ReplaceAll(text, "{{host}}", "api"), nil
			},
			Cookies: func(context.Context) ([]domain.HeaderPair, error) {
				return []domain.HeaderPair{{Name: "sid", Value: "one"}, {Name: "sid", Value: "two"}}, nil
			},
		},
		Source: `pm.test('all', () => {
			pm.expect(pm.info.requestName).to.equal('List users');
			pm.expect(pm.info.requestId).to.equal('node-1');
			pm.expect(pm.info.eventName).to.equal('test');
			pm.expect(pm.variables.replaceIn('https://{{host}}/x')).to.equal('https://api/x');
			pm.expect(pm.cookies.get('sid')).to.equal('one');
			pm.expect(pm.cookies.has('none')).to.be.false;
			pm.expect(pm.cookies.toObject()).to.eql({sid: 'one'});
			pm.environment.unset('gone');
			pm.expect(pm.environment.has('gone')).to.be.false;
			pm.expect(pm.globals.get('gone')).to.equal('2');
			pm.globals.unset('gone');
			pm.expect(pm.variables.has('gone')).to.be.false;
			pm.collectionVariables.set('kept', 1);
			pm.expect(pm.collectionVariables.get('kept')).to.equal('1');
			pm.collectionVariables.unset('kept');
			pm.expect(pm.collectionVariables.has('kept')).to.be.false;
		});`,
	})
}

// sending answers a script's requests and keeps what it was asked.
func sending(asked *[]domain.ScriptCall) domain.ScriptTools {
	return domain.ScriptTools{Send: func(_ context.Context, call domain.ScriptCall) (*domain.Response, error) {
		*asked = append(*asked, call)
		if strings.Contains(call.URL, "down") {
			return &domain.Response{Error: "connection refused"}, nil
		}
		return &domain.Response{Status: 201, Body: `{"token":"abc"}`}, nil
	}}
}

func TestSendRequestAnswersBothWays(t *testing.T) {
	asked := []domain.ScriptCall{}
	report := passesAll(t, domain.ScriptInput{Tools: sending(&asked), Source: `
		const order = [];
		pm.sendRequest('https://auth/one', (error, response) => {
			order.push('answer');
			pm.test('callback', () => {
				pm.expect(error).to.be.null;
				pm.expect(response).to.have.status(201);
				pm.expect(response.json().token).to.equal('abc');
				pm.expect(order).to.eql(['script', 'answer']);
			});
			pm.sendRequest('https://auth/two', () => { pm.test('nested', () => {}); });
		});
		order.push('script');
		pm.test('promise', async () => {
			const response = await pm.sendRequest({
				url: 'https://auth/three', method: 'post', header: {'X-One': '1'},
				body: {mode: 'urlencoded', urlencoded: [{key: 'user name', value: 'a&b'}, {key: 'off', value: '1', disabled: true}]},
			});
			response.to.have.status(201);
		});
		pm.test('refused', (done) => {
			pm.sendRequest('https://down/', (error) => { pm.expect(error.message).to.equal('connection refused'); done(); });
		});
		pm.sendRequest({url: 'https://auth/raw', method: 'PUT', header: [{key: 'X-Two', value: '2'}],
			body: {mode: 'raw', raw: '{"a":1}', options: {raw: {language: 'json'}}}}, () => {});
	`})
	if len(report.Tests) != 4 {
		t.Errorf("tests = %+v, want all four finished", report.Tests)
	}
	at := slices.IndexFunc(asked, func(call domain.ScriptCall) bool { return call.URL == "https://auth/three" })
	if at < 0 || asked[at].Method != "POST" || asked[at].Body != "user%20name=a%26b" ||
		!slices.Equal(asked[at].Headers, []domain.HeaderPair{
			{Name: "X-One", Value: "1"}, {Name: "Content-Type", Value: "application/x-www-form-urlencoded"}}) {
		t.Errorf("asked = %+v", asked)
	}
	raw := asked[slices.IndexFunc(asked, func(call domain.ScriptCall) bool { return call.URL == "https://auth/raw" })]
	if raw.Method != "PUT" || raw.Body != `{"a":1}` || domain.HeaderValue(raw.Headers, "Content-Type") != domain.MediaJSON {
		t.Errorf("raw = %+v", raw)
	}
}

func TestAScriptMayAwaitOutsideAFunction(t *testing.T) {
	asked := []domain.ScriptCall{}
	passesAll(t, domain.ScriptInput{Tools: sending(&asked), Source: `const response = await pm.sendRequest('https://auth/one');
		pm.test('awaited', () => pm.expect(response.code).to.equal(201));`})

	in := domain.ScriptInput{Scope: domain.ScriptPre, Request: request(), Variables: newFakeVars(), Tools: sending(&asked)}
	in.Source = `await pm.sendRequest('https://down/');`
	if report := NewEngine().Run(t.Context(), in); report.OK || !strings.Contains(report.Error, "connection refused") {
		t.Errorf("report = %+v, want the failure nobody caught", report)
	}
	in.Source = `pm.sendRequest('https://auth/one', () => { throw new Error('in the answer'); });`
	if report := NewEngine().Run(t.Context(), in); report.OK || !strings.Contains(report.Error, "in the answer") {
		t.Errorf("report = %+v, want the failure of the callback", report)
	}
}

func TestAnAwaitedCheckFailsWithItsReason(t *testing.T) {
	asked := []domain.ScriptCall{}
	report := NewEngine().Run(t.Context(), domain.ScriptInput{
		Scope: domain.ScriptPost, Request: request(), Response: answer(), Tools: sending(&asked),
		Source: `pm.test('late', async () => { const r = await pm.sendRequest('https://auth/one'); pm.expect(r.code).to.equal(200); });`,
	})
	if !report.OK || len(report.Tests) != 1 || report.Tests[0].Passed || report.Tests[0].Error != "expected 200, got 201" {
		t.Errorf("report = %+v", report)
	}
}

// A file named by a script would leave the device in the hands of whoever wrote the collection.
func TestAScriptCannotSendAFile(t *testing.T) {
	asked := []domain.ScriptCall{}
	for _, field := range []string{`{key: 'f', src: 'C:/keys/id_rsa'}`, `{key: 'f', type: 'file', src: ['/etc/passwd']}`} {
		report := NewEngine().Run(t.Context(), domain.ScriptInput{
			Scope: domain.ScriptPre, Request: request(), Tools: sending(&asked),
			Source: `pm.sendRequest({url: 'https://auth/', body: {mode: 'formdata', formdata: [` + field + `]}}, () => {});`,
		})
		if report.OK || len(asked) != 0 {
			t.Errorf("report = %+v, asked %+v", report, asked)
		}
	}
}

func TestAScriptsRequestsAreBounded(t *testing.T) {
	engine := NewEngine()
	engine.within = 60 * time.Millisecond
	in := domain.ScriptInput{Scope: domain.ScriptPre, Request: request(), Tools: domain.ScriptTools{
		Send: func(ctx context.Context, _ domain.ScriptCall) (*domain.Response, error) {
			select {
			case <-time.After(150 * time.Millisecond):
				return &domain.Response{Status: 200}, nil
			case <-ctx.Done():
				return &domain.Response{Error: ctx.Err().Error()}, nil
			}
		},
	}}

	// The network's time is not the script's.
	in.Source = `pm.sendRequest('https://slow/', () => console.log('answered'));`
	if report := engine.Run(t.Context(), in); !report.OK || len(report.Logs) != 1 {
		t.Errorf("report = %+v, want the answer waited for", report)
	}
	in.Source = `pm.sendRequest('https://slow/', () => { while (true) {} });`
	if report := engine.Run(t.Context(), in); report.OK || !strings.Contains(report.Error, "longer than") {
		t.Errorf("report = %+v, want the callback held to the script's time", report)
	}

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	started := time.Now()
	in.Source = `pm.sendRequest('https://slow/', () => console.log('answered'));`
	if report := engine.Run(ctx, in); report.OK || len(report.Logs) != 0 || time.Since(started) > 140*time.Millisecond {
		t.Errorf("report = %+v after %v, want it to end with the request", report, time.Since(started))
	}

	in.Tools.Send = func(context.Context, domain.ScriptCall) (*domain.Response, error) { return nil, errors.New("no") }
	in.Source = `const again = () => pm.sendRequest('https://x/', again); again();`
	if report := NewEngine().Run(t.Context(), in); report.OK || !strings.Contains(report.Error, "may send") {
		t.Errorf("report = %+v, want an endless chain stopped", report)
	}
}

// What a script sets for a collection stands for its requests until a person changes the variable itself.
func TestCollectionVariablesOfScripts(t *testing.T) {
	scripts, engine, _, _, _ := newScripts(t)
	held := func(value string) domain.VarLevels {
		return domain.VarLevels{Collection: "col-1", Variables: []domain.Variable{
			{Name: "token", Value: value, Enabled: true}, {Name: "old", Value: "1", Enabled: true}}}
	}
	engine.onRun = func(in domain.ScriptInput) domain.ScriptRun {
		if in.Source == "console.log('Collection');" {
			if err := in.Variables.Set(domain.ScopeCollection, "token", "issued"); err != nil {
				t.Error(err)
			}
			if err := in.Variables.Unset(domain.ScopeCollection, "old"); err != nil {
				t.Error(err)
			}
		}
		for _, scope := range []domain.VarScope{domain.ScopeCollection, domain.ScopeRun} {
			if value, _, _ := in.Variables.Lookup(scope, "token"); value != "issued" {
				t.Errorf("%s token = %q", scope, value)
			}
			if _, ok, _ := in.Variables.Lookup(scope, "old"); ok {
				t.Errorf("%s still holds what was unset", scope)
			}
		}
		return domain.ScriptRun{Scope: in.Scope, OK: true}
	}
	asked := pass("r-1")
	asked.Levels = held("written")
	if _, err := scripts.Before(t.Context(), ws, &asked); err != nil {
		t.Fatal(err)
	}

	if got := scripts.CollectionVariables(held("written")).Variables; len(got) != 1 || got[0].Value != "issued" {
		t.Errorf("variables = %+v, want what the script set", got)
	}
	if got := scripts.CollectionVariables(held("edited")).Variables; !slices.ContainsFunc(got, func(v domain.Variable) bool {
		return v.Name == "token" && v.Value == "edited"
	}) {
		t.Errorf("variables = %+v, want what the person wrote since", got)
	}
	other := held("written")
	other.Collection = "col-2"
	if got := scripts.CollectionVariables(other).Variables; got[0].Value != "written" {
		t.Errorf("variables = %+v, want another collection left alone", got)
	}
}
