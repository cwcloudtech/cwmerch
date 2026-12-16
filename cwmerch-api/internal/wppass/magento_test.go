package wppass

import "testing"

// Hashes written with libsodium the way Magento's Encryptor does.
func TestMagentoHashes(t *testing.T) {
	const salt = "Xh3kP0qRtY7uI9oLmN2bV5cZ8aS1dF4g"
	for _, h := range []string{
		"745dfd7e1d9fa179f8b54e23db237ad79c2c8bc78dd71a7417809f062166acfe:" + salt + ":3_32_2_67108864", // 2.4.x
		"0cf52f54a8942af43859403b01961f58a11c6593211396beb051fd245fc86b63:abc:2",                        // short salt, padded
		"6856a3c671adc159b28d6ad0376ac87180ed71f11000fdb265b956f6fe83e002:" + salt + ":1",               // sha256
		"131300c0522279bea970f0033b0fe46419a95649e22da0b5719c7016310b18ac:" + salt + ":0:2",             // md5 upgraded to argon
	} {
		hash := MagentoPrefix + h
		if !IsHash(hash) || !Check("Secret123!", hash) {
			t.Fatalf("%s: not checked", h)
		}
		if Check("secret123!", hash) {
			t.Fatalf("%s: a wrong password passes", h)
		}
		if !NeedsRehash(hash, AlgoWordPressBcrypt) || !NeedsRehash(hash, AlgoPHPass) {
			t.Fatal("a Magento hash is replaced on sign-in")
		}
	}
	for _, bad := range []string{MagentoPrefix + "abc", MagentoPrefix + ":x:1", MagentoPrefix + "a:b:9", MagentoPrefix + "a:b:3_1_1_1"} {
		if IsHash(bad) || Check("x", bad) {
			t.Fatal("accepted:", bad)
		}
	}
}
