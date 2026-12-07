package mssql

import (
	"testing"

	"quill/internal/driver"
)

func TestHintFor(t *testing.T) {
	cases := []struct {
		number int32
		msg    string
		code   string
		arg    string
	}{
		{208, "Invalid object name 'dbo.Orderz'.", driver.HintObjectNotFound, "dbo.Orderz"},
		{208, "無效的物件名稱 'dbo.Orderz'。", driver.HintObjectNotFound, "dbo.Orderz"},
		{207, "Invalid column name 'Nmae'.", driver.HintColumnNotFound, "Nmae"},
		{229, "The SELECT permission was denied on the object 'T'.", driver.HintPermission, ""},
		{245, "Conversion failed when converting the varchar value 'abc' to data type int.", driver.HintConversion, ""},
		{8115, "Arithmetic overflow error converting numeric to data type numeric.", driver.HintOverflow, ""},
		{1222, "Lock request time out period exceeded.", driver.HintLockTimeout, ""},
		{547, "The INSERT statement conflicted with the FOREIGN KEY constraint \"FK_x\".", driver.HintForeignKey, ""},
		{547, "The INSERT statement conflicted with the CHECK constraint \"CK_x\".", driver.HintCheck, ""},
		{515, "Cannot insert the value NULL into column 'name', table 'db.dbo.t'; column does not allow nulls.", driver.HintNotNull, "name"},
		{2627, "Violation of PRIMARY KEY constraint 'PK_t'.", driver.HintDuplicateKey, ""},
	}
	for _, c := range cases {
		h := hintFor(c.number, c.msg)
		if h == nil || h.Code != c.code {
			t.Errorf("%d %q: hint = %+v, want %s", c.number, c.msg, h, c.code)
			continue
		}
		if c.arg != "" && (len(h.Args) == 0 || h.Args[0] != c.arg) {
			t.Errorf("%d: args = %v, want %s", c.number, h.Args, c.arg)
		}
	}
	if h := hintFor(50000, "custom RAISERROR"); h != nil {
		t.Errorf("unexpected hint %+v", h)
	}
}
