package nav

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsTestFileAndClassify(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"internal/refund/calc_test.go", true},
		{"internal/refund/calc.go", false},
		{"src/test/java/com/acme/OrderTest.java", true},
		{"src/main/java/com/acme/Order.java", false},
		{"tests/test_refund.py", true},
		{"src/features/refund/RefundDialog.test.tsx", true},
		{"src/__tests__/api.ts", true},
	}
	for _, tc := range cases {
		if got := IsTestFile(tc.path); got != tc.want {
			t.Errorf("IsTestFile(%q)=%v, want %v", tc.path, got, tc.want)
		}
	}

	groups := Classify([]Usage{
		{Kind: KindImpl, File: "internal/refund/service.go", Line: 34},
		{File: "internal/refund/handler.go", Line: 18},
		{File: "internal/refund/calc_test.go", Line: 22},
		{Kind: KindComment, File: "internal/refund/calc.go", Line: 10},
	})
	if len(groups[KindImpl]) != 1 || len(groups[KindProd]) != 1 || len(groups[KindTest]) != 1 || len(groups[KindComment]) != 1 {
		t.Fatalf("unexpected classify distribution: %+v", groups)
	}
}

func TestExternalSDKAndProjectMethodResolution(t *testing.T) {
	// 1. Go Standard Library (fmt.Println, strings.Builder.WriteString, builtin error/make)
	goCode := `package main

import (
	"fmt"
	"strings"
)

func demo() error {
	var b strings.Builder
	b.WriteString("hi")
	fmt.Println(b.String())
	return nil
}
`
	defs := FindDefinitionsWithHint("Println", "fmt", true, "main.go", goCode, map[string]string{"main.go": goCode}, "")
	if len(defs) == 0 || !defs[0].ReadOnly || defs[0].SourceKind != "go-stdlib" || !strings.Contains(defs[0].File, "@lib/go-sdk/fmt/") {
		t.Fatalf("expected fmt.Println to resolve to Go SDK source, got %+v", defs)
	}
	defsBuilder := FindDefinitionsWithHint("WriteString", "b", true, "main.go", goCode, map[string]string{"main.go": goCode}, "")
	if len(defsBuilder) == 0 || defsBuilder[0].SourceKind != "go-stdlib" || !strings.Contains(defsBuilder[0].File, "strings/builder.go") {
		t.Fatalf("expected strings.Builder.WriteString to resolve to Go SDK strings/builder.go, got %+v", defsBuilder)
	}
	defsBuiltin := FindDefinitionsWithHint("error", "", false, "main.go", goCode, map[string]string{"main.go": goCode}, "")
	if len(defsBuiltin) == 0 || !strings.Contains(defsBuiltin[0].File, "builtin/builtin.go") {
		t.Fatalf("expected builtin error to resolve to Go SDK builtin.go, got %+v", defsBuiltin)
	}

	// 2. Java qualified return types (`Map.Entry<K, V> getEntry()`), nested generics & MyBatis XML mapper
	dir := t.TempDir()
	javaMapper := `package com.acme.mapper;
import java.util.List;
import java.util.Map;

public interface UserMapper {
    Map.Entry<String, List<String>> getEntry(Long id);
    List<String> selectActiveUsers();
}
`
	mapperXML := `<?xml version="1.0" encoding="UTF-8" ?>
<mapper namespace="com.acme.mapper.UserMapper">
    <select id="selectActiveUsers">
        SELECT name FROM users WHERE active = 1
    </select>
</mapper>
`
	javaSvc := `package com.acme.service;
import com.acme.mapper.UserMapper;
import java.util.Map;
import java.util.List;

public class UserService {
    private Map<String, List<String>> cache;
    private UserMapper userMapper;

    public void run() {
        userMapper.getEntry(1L);
        userMapper.selectActiveUsers();
        StringBuilder sb = new StringBuilder();
        sb.append("ok");
    }
}
`
	for rel, body := range map[string]string{
		"src/main/java/com/acme/mapper/UserMapper.java": javaMapper,
		"src/main/resources/mapper/UserMapper.xml":      mapperXML,
		"src/main/java/com/acme/service/UserService.java": javaSvc,
	} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	InvalidateIndex(dir)

	// Verify qualified return type `Map.Entry<...> getEntry(` is parsed as a real Java method!
	entryDefs := FindDefinitionsWithHint("getEntry", "userMapper", true, "src/main/java/com/acme/service/UserService.java", javaSvc, nil, dir)
	if len(entryDefs) == 0 || !strings.HasSuffix(entryDefs[0].File, "UserMapper.java") {
		t.Fatalf("expected Java method with qualified return type Map.Entry getEntry to resolve, got %+v", entryDefs)
	}

	// Verify Go to Implementation on MyBatis Mapper method jumps to UserMapper.xml!
	xmlImpls := FindImplementationsWithContext("selectActiveUsers", "userMapper", "src/main/java/com/acme/service/UserService.java", javaSvc, nil, dir)
	if len(xmlImpls) == 0 || xmlImpls[0].SourceKind != "xml-mapper" || !strings.HasSuffix(xmlImpls[0].File, "UserMapper.xml") {
		t.Fatalf("expected MyBatis XML mapper statement as implementation of UserMapper.selectActiveUsers, got %+v", xmlImpls)
	}

	// Verify JDK source resolution when JDK src.zip is available on this host
	if getJDKSourceIndex() != nil {
		jdkDefs := FindDefinitionsWithHint("append", "sb", true, "src/main/java/com/acme/service/UserService.java", javaSvc, nil, dir)
		if len(jdkDefs) == 0 || jdkDefs[0].SourceKind != "jdk" || !strings.Contains(jdkDefs[0].File, "StringBuilder.java") {
			t.Fatalf("expected sb.append to resolve to JDK StringBuilder.java, got %+v", jdkDefs)
		}
	}

	// 3. Structural Go interface satisfaction & Gutter Nav Markers
	goIfaceFiles := map[string]string{
		"store.go": `package app

type Store interface {
	Save(id string) error
	Load(id string) (string, error)
}

type MemoryStore struct{}
func (m *MemoryStore) Save(id string) error { return nil }
func (m *MemoryStore) Load(id string) (string, error) { return "", nil }

type Unrelated struct{}
func (u *Unrelated) Save(id string) error { return nil }
`,
	}
	impls := FindImplementationsWithContext("Store", "", "store.go", goIfaceFiles["store.go"], goIfaceFiles, "")
	foundMem := false
	foundUnrelated := false
	for _, im := range impls {
		if im.Name == "MemoryStore" || cleanReceiverType(im.Receiver) == "MemoryStore" {
			foundMem = true
		}
		if im.Name == "Unrelated" || cleanReceiverType(im.Receiver) == "Unrelated" {
			foundUnrelated = true
		}
	}
	if !foundMem || foundUnrelated {
		t.Fatalf("expected Go structural interface check to include MemoryStore and exclude partial Unrelated, got %+v", impls)
	}

	markers := ComputeGutterNavMarkers("store.go", goIfaceFiles["store.go"], goIfaceFiles, "")
	hasImplMarker, hasSuperMarker := false, false
	for _, mk := range markers {
		if mk.Kind == "impl" && mk.Symbol == "Store" {
			hasImplMarker = true
		}
		if mk.Kind == "super" && mk.Symbol == "Save" {
			hasSuperMarker = true
		}
	}
	if !hasImplMarker || !hasSuperMarker {
		t.Fatalf("expected both impl (↓) and super (↑) gutter markers, got %+v", markers)
	}
}

func TestCodeCompletionAndLiveSyntaxDiagnostics(t *testing.T) {
	hasLabel := func(items []CompletionItem, want string) bool {
		for _, it := range items {
			if it.Label == want {
				return true
			}
		}
		return false
	}

	// 1. Go stdlib dot completion (`fmt.Pr` -> Println, Printf)
	goCode := `package main

import "fmt"

type UserStore struct {
	Name string
}
func (u *UserStore) Save(id string) error { return nil }
func (u *UserStore) Load(id string) (string, error) { return "", nil }

func main() {
	var store UserStore
	fmt.Pr
	store.
	ifer
}
`
	offFmt := strings.Index(goCode, "fmt.Pr") + len("fmt.Pr")
	startFmt, fmtItems := CompleteAt("main.go", goCode, offFmt, false, map[string]string{"main.go": goCode}, "")
	if startFmt != offFmt-2 {
		t.Fatalf("expected startFmt=%d, got %d", offFmt-2, startFmt)
	}
	if !hasLabel(fmtItems, "Println") || !hasLabel(fmtItems, "Printf") {
		t.Fatalf("expected fmt.Pr to suggest Println & Printf, got %+v", fmtItems)
	}

	// 2. Go workspace receiver dot completion (`store.` -> Save, Load)
	offStore := strings.Index(goCode, "store.") + len("store.")
	_, storeItems := CompleteAt("main.go", goCode, offStore, false, map[string]string{"main.go": goCode}, "")
	if !hasLabel(storeItems, "Save") || !hasLabel(storeItems, "Load") {
		t.Fatalf("expected store. to suggest Save & Load methods, got %+v", storeItems)
	}

	// 3. Go snippet & keyword completion (`ifer` -> `iferr`)
	offIfer := strings.Index(goCode, "ifer") + len("ifer")
	_, snipItems := CompleteAt("main.go", goCode, offIfer, false, map[string]string{"main.go": goCode}, "")
	if !hasLabel(snipItems, "iferr") {
		t.Fatalf("expected ifer to suggest iferr snippet, got %+v", snipItems)
	}

	// 4. Java @Annotation completion + workspace receiver dot completion + JDK StringBuilder dot completion
	javaMapper := `package com.acme;
public interface UserMapper {
    java.util.Map.Entry<String, Object> getEntry(Long id);
    int deleteById(Long id);
}
`
	javaSvc := `package com.acme;
@Rest
public class UserService {
    private UserMapper userMapper;
    @Over
    public void run() {
        StringBuilder sb = new StringBuilder();
        userMapper.
        sb.ap
    }
}
`
	javaFiles := map[string]string{
		"src/UserMapper.java":  javaMapper,
		"src/UserService.java": javaSvc,
	}
	offRest := strings.Index(javaSvc, "@Rest") + len("@Rest")
	startRest, annItems := CompleteAt("src/UserService.java", javaSvc, offRest, false, javaFiles, "")
	if startRest != strings.Index(javaSvc, "@Rest") || !hasLabel(annItems, "@RestController") {
		t.Fatalf("expected @Rest to complete @RestController starting at '@', start=%d items=%+v", startRest, annItems)
	}
	offOver := strings.Index(javaSvc, "@Over") + len("@Over")
	_, overItems := CompleteAt("src/UserService.java", javaSvc, offOver, false, javaFiles, "")
	if !hasLabel(overItems, "@Override") {
		t.Fatalf("expected @Over to complete @Override, got %+v", overItems)
	}
	offMapper := strings.Index(javaSvc, "userMapper.") + len("userMapper.")
	_, mapperItems := CompleteAt("src/UserService.java", javaSvc, offMapper, false, javaFiles, "")
	if !hasLabel(mapperItems, "getEntry") || !hasLabel(mapperItems, "deleteById") {
		t.Fatalf("expected userMapper. to suggest getEntry & deleteById, got %+v", mapperItems)
	}
	if getJDKSourceIndex() != nil {
		offSb := strings.Index(javaSvc, "sb.ap") + len("sb.ap")
		_, sbItems := CompleteAt("src/UserService.java", javaSvc, offSb, false, javaFiles, "")
		if !hasLabel(sbItems, "append") {
			t.Fatalf("expected sb.ap to suggest JDK StringBuilder.append, got %+v", sbItems)
		}
	}

	// 5. Live Syntax Diagnostics (Go AST parser, Java bracket/quote balance, JSON syntax)
	if diags := CheckSyntax("ok.go", "package main\nfunc main() {}\n"); len(diags) != 0 {
		t.Fatalf("expected valid Go file to have 0 diagnostics, got %+v", diags)
	}
	if diags := CheckSyntax("bad.go", "package main\nfunc main( {\n}\n"); len(diags) == 0 {
		t.Fatalf("expected broken Go file to report go/parser syntax diagnostic")
	}
	if diags := CheckSyntax("bad.java", "public class Foo {\n    void run() {\n        String s = \"unterminated;\n}\n"); len(diags) == 0 {
		t.Fatalf("expected broken Java file to report unclosed string/brace diagnostic")
	}
	if diags := CheckSyntax("ok.java", "public class Foo {\n    void run() {\n        String s = \"ok }]\";\n    }\n}\n"); len(diags) != 0 {
		t.Fatalf("expected valid Java file with braces inside string to have 0 diagnostics, got %+v", diags)
	}
	if diags := CheckSyntax("bad.json", "{\"a\": 1,}"); len(diags) == 0 {
		t.Fatalf("expected invalid JSON trailing comma to report diagnostic")
	}
}

func TestWincDefinitionResolutionAndLocalUsages(t *testing.T) {
	// 1. Foreign receiver vs same-file same-named method + Winc NamedAfter disambiguation (Java Spring)
	javaCtrl := `package com.acme.web;

import com.acme.service.ISysUserService;

public class UserController {
    private ISysUserService userService;

    public Object getUserById(Long id) {
        return userService.getUserById(id);
    }
}
`
	javaSvcIface := `package com.acme.service;

public interface ISysUserService {
    Object getUserById(Long id);
}
`
	javaUnrelated := `package com.acme.order;

public class OrderService {
    public Object getUserById(Long id) {
        return null;
    }
}
`
	javaMem := map[string]string{
		"src/web/UserController.java":      javaCtrl,
		"src/service/ISysUserService.java": javaSvcIface,
		"src/order/OrderService.java":      javaUnrelated,
		"README.md":                        "public Object getUserById(Long id) {}\n",
	}
	// Caret on `getUserById` in `return userService.getUserById(id);` (line 9)
	ctrlLines := strings.Split(javaCtrl, "\n")
	colCall := strings.Index(ctrlLines[8], "getUserById")
	res := ResolveDefinitionWinc("src/web/UserController.java", javaCtrl, 9, colCall, nil, javaMem, "")
	if res.Action != ActionJump || len(res.Targets) != 1 || res.Targets[0].File != "src/service/ISysUserService.java" {
		t.Fatalf("expected Winc foreign-receiver + NamedAfter to jump directly to ISysUserService.java, got action=%v targets=%+v", res.Action, res.Targets)
	}

	// 2. Go exported struct field chain (`a.State.OpenFile`)
	goApp := `package app

type App struct {
	State *AppState
}

func (a *App) boot() {
	a.State.OpenFile("main.go")
}
`
	goState := `package app

type AppState struct{}

func (s *AppState) OpenFile(p string) {}
`
	goOther := `package app

type Other struct{}

func (o *Other) OpenFile(p string) {}
`
	goMem := map[string]string{
		"app.go":   goApp,
		"state.go": goState,
		"other.go": goOther,
	}
	appLines := strings.Split(goApp, "\n")
	colOpen := strings.Index(appLines[7], "OpenFile")
	resGo := ResolveDefinitionWinc("app.go", goApp, 8, colOpen, nil, goMem, "")
	if resGo.Action != ActionJump || len(resGo.Targets) != 1 || resGo.Targets[0].File != "state.go" {
		t.Fatalf("expected Go struct field receiver `a.State.OpenFile` to jump to state.go, got action=%v targets=%+v", resGo.Action, resGo.Targets)
	}

	// 3. Reassignment (`total = total + 1`) jumps UP to original declaration (`total := 0`),
	//    while caret on `total := 0` returns function-scoped local usages (excluding other functions & comments!)
	goLocal := `package main

func fnA() int {
	total := 0
	// total in comment must be ignored
	total = total + 1
	return total
}

func fnB() int {
	total := 99
	return total
}
`
	localMem := map[string]string{"local.go": goLocal}
	localLines := strings.Split(goLocal, "\n")
	colReassign := strings.Index(localLines[5], "total")
	resReassign := ResolveDefinitionWinc("local.go", goLocal, 6, colReassign, nil, localMem, "")
	if resReassign.Action != ActionJump || len(resReassign.Targets) != 1 || resReassign.Targets[0].Line != 4 {
		t.Fatalf("expected reassignment `total = total + 1` to jump up to line 4 declaration, got action=%v targets=%+v", resReassign.Action, resReassign.Targets)
	}

	colDecl := strings.Index(localLines[3], "total")
	resLocalU := ResolveDefinitionWinc("local.go", goLocal, 4, colDecl, nil, localMem, "")
	if resLocalU.Action != ActionLocalUsages || len(resLocalU.LocalUsages) != 2 {
		t.Fatalf("expected local decl `total := 0` to yield 2 function-scoped usages (lines 6 & 7 only), got action=%v usages=%+v", resLocalU.Action, resLocalU.LocalUsages)
	}
	if resLocalU.LocalUsages[0].Line != 6 || resLocalU.LocalUsages[1].Line != 7 {
		t.Fatalf("expected local usages strictly on lines 6 and 7, got %+v", resLocalU.LocalUsages)
	}

	// 4. Dirty unsaved buffer jump + TS arrow/interface declarations + comment exclusion
	tsCaller := `import { verifyToken } from "./auth";
// const verifyToken = () => {}
export function run() {
    verifyToken("abc");
}
`
	tsAuthDirty := `export interface AuthClient {
    verifyToken(token: string): Promise<boolean>;
}
export const verifyToken = async (token: string) => true;
`
	callerLines := strings.Split(tsCaller, "\n")
	colVerify := strings.Index(callerLines[3], "verifyToken")
	dirty := map[string]string{
		"src/auth.ts": tsAuthDirty,
	}
	resTS := ResolveDefinitionWinc("src/main.ts", tsCaller, 4, colVerify, dirty, map[string]string{"src/main.ts": tsCaller}, "")
	if (resTS.Action != ActionJump && resTS.Action != ActionChoose) || len(resTS.Targets) == 0 || resTS.Targets[0].File != "src/auth.ts" {
		t.Fatalf("expected dirty TS buffer `src/auth.ts` to resolve verifyToken (ignoring comment on line 2), got action=%v targets=%+v", resTS.Action, resTS.Targets)
	}
}

func TestSignatureHintRichCompletionAndSQLSchemaCompletion(t *testing.T) {
	// 1. Live parameter signature hint (Java workspace method + active param index)
	svcSrc := `package com.acme.service;
public class UserService {
    public boolean updateProfile(Long userId, String nickname, int roleLevel) {
        return true;
    }
}
`
	ctrlSrc := `package com.acme.web;
import com.acme.service.UserService;
public class UserController {
    private UserService userService;
    void save(Long id) {
        userService.updateProfile(id, "alice", );
    }
}
`
	mem := map[string]string{
		"UserService.java":    svcSrc,
		"UserController.java": ctrlSrc,
	}
	off := strings.Index(ctrlSrc, `"alice", `) + len(`"alice", `)
	hint, ok := ComputeSignatureHint("UserController.java", ctrlSrc, off, nil, mem, "")
	if !ok {
		t.Fatal("expected ComputeSignatureHint to match userService.updateProfile")
	}
	if hint.Callee != "updateProfile" || hint.ActiveParam != 2 || len(hint.Params) != 3 {
		t.Fatalf("unexpected signature hint: %+v", hint)
	}
	if !strings.Contains(hint.Params[2], "roleLevel") {
		t.Fatalf("expected 3rd param to contain roleLevel, got %+v", hint.Params)
	}

	// Built-in fallback signature hint for Go fmt.Printf
	goCall := "package main\nfunc f() { fmt.Printf(\"%s\", x) }\n"
	goOff := strings.Index(goCall, "x)")
	goHint, ok := ComputeSignatureHint("main.go", goCall, goOff, nil, map[string]string{"main.go": goCall}, "")
	if !ok || goHint.ActiveParam != 1 || goHint.Callee != "Printf" {
		t.Fatalf("expected stdlib fmt.Printf hint with ActiveParam=1, got ok=%v hint=%+v", ok, goHint)
	}

	// 2. Rich code completion: Java built-in dot members + dirty buffer + >60 workspace symbols
	javaDot := `package com.acme;
import java.util.List;
import java.util.Objects;
class Demo {
    void f(List<String> items) {
        items.str
        Objects.req
        System.out.pr
    }
}
`
	hasLabel := func(items []CompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}
	offItems := strings.Index(javaDot, "items.str") + len("items.str")
	_, itemsComp := CompleteAtWithDirty("Demo.java", javaDot, offItems, false, nil, map[string]string{"Demo.java": javaDot}, "")
	if !hasLabel(itemsComp, "stream") {
		t.Fatalf("expected Java List<String> dot completion to include stream(), got %+v", itemsComp)
	}
	offObj := strings.Index(javaDot, "Objects.req") + len("Objects.req")
	_, objComp := CompleteAtWithDirty("Demo.java", javaDot, offObj, false, nil, map[string]string{"Demo.java": javaDot}, "")
	if !hasLabel(objComp, "requireNonNull") {
		t.Fatalf("expected Java Objects. dot completion to include requireNonNull(), got %+v", objComp)
	}
	offSys := strings.Index(javaDot, "System.out.pr") + len("System.out.pr")
	_, sysComp := CompleteAtWithDirty("Demo.java", javaDot, offSys, false, nil, map[string]string{"Demo.java": javaDot}, "")
	if !hasLabel(sysComp, "println") {
		t.Fatalf("expected Java System.out. dot completion to include println(), got %+v", sysComp)
	}

	// Dirty buffer member completion in Go
	dirtyGo := map[string]string{
		"svc.go": "package app\ntype BillingSvc struct{}\nfunc (b *BillingSvc) ChargeInvoice(id string) error { return nil }\n",
	}
	callerGo := "package app\nfunc run(svc *BillingSvc) {\n\tsvc.Ch\n}\n"
	offGo := strings.Index(callerGo, "svc.Ch") + len("svc.Ch")
	_, goComp := CompleteAtWithDirty("main.go", callerGo, offGo, false, dirtyGo, map[string]string{"main.go": callerGo}, "")
	if !hasLabel(goComp, "ChargeInvoice") {
		t.Fatalf("expected dirty Go buffer method ChargeInvoice in dot completions, got %+v", goComp)
	}

	// Large workspace pool (>80 symbols starting with 'z' or 'a') must not drop real symbol on 1-char prefix
	var bigPkg strings.Builder
	bigPkg.WriteString("package app\n")
	for i := 0; i < 90; i++ {
		bigPkg.WriteString("func alphaHelper" + string(rune('A'+(i%26))) + string(rune('0'+(i/26))) + "() {}\n")
	}
	bigPkg.WriteString("func auditOrderTotal() {}\n")
	wsMem := map[string]string{
		"helpers.go": bigPkg.String(),
		"use.go":     "package app\nfunc main() { a }\n",
	}
	offA := strings.Index(wsMem["use.go"], "{ a") + 3
	_, bigComp := CompleteAtWithDirty("use.go", wsMem["use.go"], offA, false, nil, wsMem, "")
	if !hasLabel(bigComp, "auditOrderTotal") {
		t.Fatalf("expected large workspace pool (>90 symbols) to preserve auditOrderTotal on 1-char prefix 'a', got %d items", len(bigComp))
	}

	// 3. Schema-aware SQL completion & formatter (DataGrip)
	sqlCtx := SQLCompletionCtx{
		Dialect:      "postgres",
		Database:     "food",
		ActiveSchema: "public",
		Schemas: []SQLSchemaMeta{
			{
				Name:   "public",
				Tables: []string{"food_material", "food_category"},
				Columns: map[string][]SQLColumnMeta{
					"food_material": {
						{Name: "id", Type: "bigint", IsPK: true},
						{Name: "name", Type: "varchar(128)"},
						{Name: "category_id", Type: "int"},
						{Name: "one_category", Type: "varchar(64)"},
					},
					"food_category": {
						{Name: "id", Type: "int", IsPK: true},
						{Name: "title", Type: "varchar(64)"},
					},
				},
			},
		},
	}

	// 3a. FROM clause -> suggests tables
	qFrom := "SELECT * FROM f"
	_, fromItems := CompleteSQL(qFrom, len(qFrom), false, sqlCtx)
	if !hasLabel(fromItems, "food_material") || !hasLabel(fromItems, "food_category") {
		t.Fatalf("expected FROM completion to include food_material and food_category, got %+v", fromItems)
	}

	// 3b. Alias dot completion (`fm.`) -> suggests columns with types
	qAlias := "SELECT fm. FROM food_material fm WHERE fm.id > 10"
	offAlias := strings.Index(qAlias, "fm.") + 3
	_, aliasItems := CompleteSQL(qAlias, offAlias, false, sqlCtx)
	if !hasLabel(aliasItems, "name") || !hasLabel(aliasItems, "category_id") || !hasLabel(aliasItems, "one_category") {
		t.Fatalf("expected alias dot completion fm. to suggest food_material columns, got %+v", aliasItems)
	}

	// 3c. Schema dot completion (`public.`) -> suggests schema tables
	qSchema := "SELECT * FROM public."
	_, schemaItems := CompleteSQL(qSchema, len(qSchema), false, sqlCtx)
	if !hasLabel(schemaItems, "food_material") {
		t.Fatalf("expected schema dot completion public. to include food_material, got %+v", schemaItems)
	}

	// 3d. WHERE clause completion -> suggests columns of referenced table
	qWhere := "SELECT * FROM food_material WHERE cat"
	_, whereItems := CompleteSQL(qWhere, len(qWhere), false, sqlCtx)
	if !hasLabel(whereItems, "category_id") {
		t.Fatalf("expected WHERE completion to include category_id, got %+v", whereItems)
	}

	// 3e. Redis completion
	redisCtx := SQLCompletionCtx{
		Dialect: "redis",
		Schemas: []SQLSchemaMeta{{Name: "db0", Tables: []string{"user:profile:42", "session:token:99"}}},
	}
	_, redisItems := CompleteSQL("HG", 2, false, redisCtx)
	if !hasLabel(redisItems, "HGETALL") {
		t.Fatalf("expected Redis completion to include HGETALL, got %+v", redisItems)
	}

	// 3f. SQL Formatter
	formatted := FormatSQL("select id, name from food_material where category_id = 11 order by id desc limit 100")
	if !strings.Contains(formatted, "\nFROM ") || !strings.Contains(formatted, "\nWHERE ") || !strings.Contains(formatted, "\nORDER BY ") {
		t.Fatalf("expected FormatSQL to produce multi-line uppercase SQL clauses, got:\n%s", formatted)
	}
}
