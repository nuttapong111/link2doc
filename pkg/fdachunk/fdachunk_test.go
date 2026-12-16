package fdachunk

import (
	"fmt"
	"strings"
	"testing"
)

func TestListMode(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntitle: ประกาศ ชื่อวัตถุที่ห้ามใช้\n---\n# หัว\nข้อความนำ\n\nบัญชีแนบท้าย\n| ลำดับ | ชื่อวัตถุ | CAS Number |\n|---|---|---|\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "| %d | สาร %d | %d-00-0 |\n", i, i, 1000+i)
	}
	r := Build(b.String(), "a.md", Auto)
	if r.Mode != List || len(r.Chunks) != 61 {
		t.Fatalf("mode %s chunks %d", r.Mode, len(r.Chunks))
	}
	want := "【เอกสาร: ประกาศ ชื่อวัตถุที่ห้ามใช้】 (ส่วนต่อ 2/61)\nบัญชีแนบท้าย — แถวที่ 1\nลำดับ: 1\nชื่อวัตถุ: สาร 1\nCAS Number: 1001-00-0"
	if r.Chunks[1] != want {
		t.Fatalf("got %q", r.Chunks[1])
	}
}

func TestGeneralSizesAndTableHeader(t *testing.T) {
	var b strings.Builder
	b.WriteString("# คู่มือ\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "## %d. หัวข้อ\n%s\n", i, strings.Repeat("เนื้อหา ", 60))
	}
	r := Build(b.String(), "คู่มือ.md", "")
	if r.Mode != General || len(r.Chunks) < 5 {
		t.Fatalf("mode %s chunks %d", r.Mode, len(r.Chunks))
	}
	for _, c := range r.Chunks {
		if rlen(c) > MaxLen+200 {
			t.Fatalf("chunk too long: %d", rlen(c))
		}
	}
	tb := "# ตาราง\n| a | b |\n|---|---|\n"
	for i := 0; i < 30; i++ {
		tb += fmt.Sprintf("| %d | %s |\n", i, strings.Repeat("x", 100))
	}
	r = Build(tb, "t.md", "")
	if len(r.Chunks) != 2 || !strings.Contains(r.Chunks[1], "| a | b |\n|---|---|\n|") {
		t.Fatalf("header not repeated: %d %q", len(r.Chunks), r.Chunks[len(r.Chunks)-1][:80])
	}
}

func TestSeqAndQA(t *testing.T) {
	s := "บัญชี\n"
	for i := 1; i <= 20; i++ {
		s += fmt.Sprintf("ลำดับ %d — สาร %d\nรายละเอียด\n", i, i)
	}
	r := Build(s, "s.md", "")
	if r.Mode != Seq || len(r.Chunks) != 21 || !strings.HasSuffix(r.Chunks[2], "ลำดับ 2 — สาร 2\nรายละเอียด") {
		t.Fatalf("seq %s %d %q", r.Mode, len(r.Chunks), r.Chunks[2])
	}
	q := "FAQ\n"
	for i := 1; i <= 10; i++ {
		q += fmt.Sprintf("ถาม: เรื่อง %d\nตอบ: คำตอบ %d\n", i, i)
	}
	if r := Build(q, "q.md", ""); r.Mode != QA || len(r.Chunks) != 11 {
		t.Fatalf("qa %s %d", r.Mode, len(r.Chunks))
	}
	if !strings.Contains(Build(q, "q.md", "").Text, "\n#####\n") {
		t.Fatal("separator missing")
	}
}
