package woo

import (
	"strings"

	"github.com/nyaruka/phonenumbers"
)

// ValidPhone checks a phone number the shop's way. basic: 8 to 15 digits,
// with + . - ( ) and spaces. international: a number that exists in the
// customer's country (country: ISO code, "TN"), or in any country when it
// starts with its +code or 00 ("+33 6 12 34 56 78" from Tunisia), by
// Google's libphonenumber rules (length and prefixes per country).
func ValidPhone(phone, country, mode string) bool {
	p := strings.TrimSpace(phone)
	if !basicPhone(p) {
		return false
	}
	if mode != PhoneInternational {
		return true
	}
	if strings.HasPrefix(p, "00") {
		p = "+" + strings.TrimPrefix(p, "00")
	}
	region := strings.ToUpper(strings.TrimSpace(country))
	if region == "" || strings.HasPrefix(p, "+") {
		region = "ZZ" // the number carries its country
	}
	n, err := phonenumbers.Parse(p, region)
	if err != nil {
		return false
	}
	return phonenumbers.IsValidNumber(n)
}

// ValidPhoneIn is ValidPhone for a number that may belong to any of these
// countries (the checkout's billing and delivery countries).
func ValidPhoneIn(phone string, countries []string, mode string) bool {
	if len(countries) == 0 {
		return ValidPhone(phone, "", mode)
	}
	for _, c := range countries {
		if ValidPhone(phone, c, mode) {
			return true
		}
	}
	return false
}

// basicPhone: 8 to 15 digits, with + . - ( ) and spaces.
func basicPhone(p string) bool {
	digits := 0
	for _, r := range p {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' || r == ' ' || r == '.' || r == '-' || r == '(' || r == ')':
		default:
			return false
		}
	}
	return digits >= 8 && digits <= 15
}
