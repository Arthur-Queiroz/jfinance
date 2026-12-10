package importer

import "testing"

func TestParseCSVAndOFX(t *testing.T) {
	csvData := []byte("Data;Descrição;Valor\n10/12/2026;IFOOD *RESTAURANTE;-42,90\n05/12/2026;SALARIO EMPRESA;6.500,00\n")
	rows, err := ParseCSV(csvData)
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if rows[0].OccurredAt != "2026-12-10" || rows[0].AmountCents != 4290 || rows[0].Type != "expense" {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if rows[1].AmountCents != 650000 || rows[1].Type != "income" {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}

	ofxData := []byte(`<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>
<STMTTRN>
<TRNTYPE>DEBIT
<DTPOSTED>20261209120000[-3:GMT]
<TRNAMT>-19.50
<FITID>FIT12345
<MEMO>UBER TRIP
</STMTTRN>
</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`)
	ofxRows, err := ParseOFX(ofxData)
	if err != nil {
		t.Fatalf("ParseOFX error: %v", err)
	}
	if len(ofxRows) != 1 || ofxRows[0].AmountCents != 1950 || ofxRows[0].Type != "expense" || ofxRows[0].OccurredAt != "2026-12-09" {
		t.Fatalf("unexpected ofx rows: %+v", ofxRows)
	}
}
