package reports

import (
	"fmt"
	"time"
	_ "time/tzdata"
)

const maxSpanDays = 93

var tehran *time.Location

func init() {
	loc, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		loc = time.FixedZone("Asia/Tehran", 3*3600+30*60)
	}
	tehran = loc
}

// ParseJalaliRange converts a half-open Jalali date interval into UTC bounds.
// Dates are calendar days in Asia/Tehran: [start 00:00, end 00:00).
func ParseJalaliRange(startJalali, endJalali string) (time.Time, time.Time, error) {
	sy, sm, sd, err := parseJalaliDate(startJalali)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	ey, em, ed, err := parseJalaliDate(endJalali)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start := jalaliDayStartUTC(sy, sm, sd)
	end := jalaliDayStartUTC(ey, em, ed)
	if !end.After(start) {
		return time.Time{}, time.Time{}, fmt.Errorf("end must be after start")
	}
	if end.Sub(start) > maxSpanDays*24*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("date span exceeds %d days", maxSpanDays)
	}
	return start, end, nil
}

func parseJalaliDate(value string) (int, int, int, error) {
	var y, m, d int
	if _, err := fmt.Sscanf(value, "%d-%d-%d", &y, &m, &d); err != nil {
		return 0, 0, 0, fmt.Errorf("invalid Jalali date %q", value)
	}
	if fmt.Sprintf("%04d-%02d-%02d", y, m, d) != value {
		return 0, 0, 0, fmt.Errorf("Jalali date must be YYYY-MM-DD, got %q", value)
	}
	if !validJalali(y, m, d) {
		return 0, 0, 0, fmt.Errorf("invalid Jalali date %q", value)
	}
	return y, m, d, nil
}

func jalaliDayStartUTC(jy, jm, jd int) time.Time {
	gy, gm, gd := jalaliToGregorian(jy, jm, jd)
	local := time.Date(gy, time.Month(gm), gd, 0, 0, 0, 0, tehran)
	return local.UTC()
}

func validJalali(jy, jm, jd int) bool {
	if jy < 1 || jm < 1 || jm > 12 || jd < 1 {
		return false
	}
	return jd <= jalaliMonthLength(jy, jm)
}

func jalaliMonthLength(jy, jm int) int {
	if jm <= 6 {
		return 31
	}
	if jm <= 11 {
		return 30
	}
	if isJalaliLeap(jy) {
		return 30
	}
	return 29
}

func isJalaliLeap(jy int) bool {
	y1, m1, d1 := jalaliToGregorian(jy, 12, 30)
	y2, m2, d2 := jalaliToGregorian(jy, 12, 29)
	next := time.Date(y2, time.Month(m2), d2+1, 0, 0, 0, 0, time.UTC)
	return y1 == next.Year() && m1 == int(next.Month()) && d1 == next.Day()
}

func jalaliToGregorian(jy, jm, jd int) (int, int, int) {
	jy -= 979
	jm -= 1
	jd -= 1
	jDayNo := 365*jy + (jy/33)*8 + ((jy%33)+3)/4
	for i := 0; i < jm; i++ {
		if i < 6 {
			jDayNo += 31
		} else {
			jDayNo += 30
		}
	}
	jDayNo += jd
	gDayNo := jDayNo + 79
	gy := 1600 + 400*(gDayNo/146097)
	gDayNo %= 146097
	leap := true
	if gDayNo >= 36525 {
		gDayNo--
		gy += 100 * (gDayNo / 36524)
		gDayNo %= 36524
		if gDayNo >= 365 {
			gDayNo++
		} else {
			leap = false
		}
	}
	gy += 4 * (gDayNo / 1461)
	gDayNo %= 1461
	if gDayNo >= 366 {
		leap = false
		gDayNo--
		gy += gDayNo / 365
		gDayNo %= 365
	}
	gd := gDayNo + 1
	salA := []int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if leap {
		salA[2] = 29
	}
	gm := 1
	for gm <= 12 && gd > salA[gm] {
		gd -= salA[gm]
		gm++
	}
	return gy, gm, gd
}
