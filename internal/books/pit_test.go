package books

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pitLedger(revenue map[string]string, zus ...ZUSPayment) *Ledger {
	l := &Ledger{
		Settings: &Settings{RyczaltRate: NewFraction(dec("0.12"))},
		Register: map[int][]RegisterEntry{},
		ZUS:      zus,
		HealthModes: map[int]HealthMode{
			2026: {Year: 2026, Mode: HealthCurrentYear}, 2027: {Year: 2027, Mode: HealthCurrentYear},
		},
	}
	for date, amount := range revenue {
		d := mustDate(date)
		l.Register[d.Time().Year()] = append(l.Register[d.Time().Year()], RegisterEntry{RevenueDate: d, Rate: NewFraction(dec("0.12")), Amount: NewMoney(dec(amount))})
	}
	return l
}

func zusPaid(date, social, health string) ZUSPayment {
	return ZUSPayment{Date: mustDate(date), ForMonth: mustDate(date).Month(), Social: NewMoney(dec(social)), Health: NewMoney(dec(health))}
}

func TestPIT_NormalMonth(t *testing.T) {
	l := pitLedger(map[string]string{"2026-09-30": "21014.50"}, zusPaid("2026-09-18", "1600.32", "830.15"))

	got := l.PIT(NewMonth(2026, time.September))
	assert.Equal(t, "21014.50", got.Revenue.StringFixed(2))
	assert.Equal(t, "1600.32", got.SocialPaid.StringFixed(2))
	assert.Equal(t, "415.08", got.HealthPaidHalf.StringFixed(2), "half of 830.15, rounded to grosze")
	// 21014.50 - 1600.32 - 415.08 = 18999.10 -> 18999; 12% = 2279.88 -> 2280
	assert.Equal(t, "18999", got.Base.StringFixed(0))
	assert.Equal(t, "2280", got.Tax.StringFixed(0))
	assert.True(t, got.CarryOut.IsZero())
	assert.Equal(t, "2026-10-20", got.Due.String())
}

func TestPIT_RoundsHalfUp(t *testing.T) {
	l := pitLedger(map[string]string{"2026-09-30": "1004.50"})
	got := l.PIT(NewMonth(2026, time.September))
	assert.Equal(t, "1005", got.Base.StringFixed(0))
	assert.Equal(t, "121", got.Tax.StringFixed(0), "12% of 1005 = 120.60")
}

func TestPIT_CarryForward(t *testing.T) {
	l := pitLedger(
		map[string]string{"2026-02-28": "1000", "2026-03-31": "5000"},
		zusPaid("2026-01-19", "1600", "800"),
		zusPaid("2026-02-18", "1600", "800"),
		zusPaid("2026-03-18", "1600", "800"),
	)

	jan := l.PIT(NewMonth(2026, time.January))
	assert.Equal(t, "0", jan.Base.StringFixed(0))
	assert.Equal(t, "2000.00", jan.CarryOut.StringFixed(2), "1600 + 400 with no revenue")

	feb := l.PIT(NewMonth(2026, time.February))
	assert.Equal(t, "2000.00", feb.CarryIn.StringFixed(2))
	assert.Equal(t, "3000.00", feb.CarryOut.StringFixed(2), "1000 - 2000 - 2000")

	mar := l.PIT(NewMonth(2026, time.March))
	// 5000 - 2000 - 3000 = 0
	assert.Equal(t, "0", mar.Base.StringFixed(0))
	assert.True(t, mar.CarryOut.IsZero())

	apr := l.PIT(NewMonth(2026, time.April))
	assert.True(t, apr.CarryIn.IsZero())
	assert.True(t, apr.Revenue.IsZero())
}

func TestPIT_CarryResetsInJanuaryAndDecemberIsExported(t *testing.T) {
	l := pitLedger(nil, zusPaid("2026-12-18", "1600", "800"))

	dec26 := l.PIT(NewMonth(2026, time.December))
	assert.Equal(t, "2000.00", dec26.CarryOut.StringFixed(2), "left for PIT-28")

	jan27 := l.PIT(NewMonth(2027, time.January))
	assert.True(t, jan27.CarryIn.IsZero())
}

func TestPIT_UsesRegisterIncludingCorrections(t *testing.T) {
	l := pitLedger(map[string]string{"2026-10-31": "1000"})
	l.Register[2026] = append(l.Register[2026], RegisterEntry{RevenueDate: mustDate("2026-10-01"), Rate: NewFraction(dec("0.12")), Amount: NewMoney(dec("-250")), Notes: "korekta lp 1 z 2026-09"})

	got := l.PIT(NewMonth(2026, time.October))
	assert.Equal(t, "750.00", got.Revenue.StringFixed(2))
	require.Equal(t, "90", got.Tax.StringFixed(0))
}
