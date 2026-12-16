package wppass

import (
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// MagentoPrefix marks a Magento 2 customer password hash kept by an import
// ("$magento$" + "hash:salt:version"): cwmerch checks it, then replaces it
// with its own on the customer's first sign-in.
const MagentoPrefix = "$magento$"

// Magento's hash versions (Magento\Framework\Encryption\Encryptor).
const (
	magentoMD5           = 0
	magentoSHA256        = 1
	magentoArgon2ID13    = 2
	magentoArgon2ID13Agn = 3 // "3_<seed bytes>_<ops limit>_<mem limit>"
)

// isMagento: a hash an import kept that checkMagento can read.
func isMagento(hash string) bool {
	_, _, versions, ok := splitMagento(hash)
	return ok && len(versions) > 0
}

type magentoVersion struct {
	v              int
	seed, ops, mem int
}

// splitMagento reads "$magento$hash:salt:version[:version...]" (the
// versions a hash was upgraded through, in order; "hash:salt" alone is an
// MD5 from Magento 1).
func splitMagento(hash string) (string, string, []magentoVersion, bool) {
	if !strings.HasPrefix(hash, MagentoPrefix) {
		return "", "", nil, false
	}
	parts := strings.SplitN(hash[len(MagentoPrefix):], ":", 3)
	if len(parts) < 2 || parts[0] == "" {
		return "", "", nil, false
	}
	if len(parts) == 2 {
		if len(parts[0]) == 64 {
			return parts[0], parts[1], []magentoVersion{{v: magentoSHA256}}, true
		}
		return parts[0], parts[1], []magentoVersion{{v: magentoMD5}}, true
	}
	out := []magentoVersion{}
	for _, s := range strings.Split(parts[2], ":") {
		f := strings.Split(s, "_")
		v, err := strconv.Atoi(f[0])
		if err != nil || v < 0 || v > magentoArgon2ID13Agn {
			return "", "", nil, false
		}
		mv := magentoVersion{v: v, seed: 32, ops: 2, mem: 67108864}
		if v == magentoArgon2ID13Agn && len(f) == 4 {
			seed, e1 := strconv.Atoi(f[1])
			ops, e2 := strconv.Atoi(f[2])
			mem, e3 := strconv.Atoi(f[3])
			if e1 != nil || e2 != nil || e3 != nil || seed < 16 || seed > 64 || ops < 1 || ops > 10 || mem < 8192 || mem > 1<<30 {
				return "", "", nil, false
			}
			mv.seed, mv.ops, mv.mem = seed, ops, mem
		}
		out = append(out, mv)
	}
	return parts[0], parts[1], out, true
}

// magentoArgon is Magento's getArgonHash: libsodium's crypto_pwhash
// (Argon2id 1.3, one lane) over the first 16 bytes of the salt, hex.
func magentoArgon(data, salt string, v magentoVersion) string {
	s := []byte(salt)
	if len(s) > 16 {
		s = s[:16]
	}
	for len(s) > 0 && len(s) < 16 { // str_pad with the salt itself
		s = append(s, s[:min(len(s), 16-len(s))]...)
	}
	return hex.EncodeToString(argon2.IDKey([]byte(data), s, uint32(v.ops), uint32(v.mem/1024), 1, uint32(v.seed)))
}

// checkMagento reports whether password matches a kept Magento hash.
func checkMagento(password, hash string) bool {
	want, salt, versions, ok := splitMagento(hash)
	if !ok {
		return false
	}
	got := password
	for _, v := range versions {
		switch v.v {
		case magentoMD5:
			sum := md5.Sum([]byte(salt + got))
			got = hex.EncodeToString(sum[:])
		case magentoSHA256:
			sum := sha256.Sum256([]byte(salt + got))
			got = hex.EncodeToString(sum[:])
		default:
			got = magentoArgon(got, salt, v)
		}
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(strings.ToLower(want))) == 1
}
