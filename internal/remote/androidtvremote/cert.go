package androidtvremote

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"
)

// clientCertificate is the material persisted in CredentialProvider. It is
// stored as a single opaque secret string (PEM certificate followed by PEM
// private key) and is never logged or placed in errors/metadata.
type clientCertificate struct {
	certPEM []byte
	keyPEM  []byte
	tls     tls.Certificate
}

func generateClientCertificate(clientName string) (*clientCertificate, error) {
	if strings.TrimSpace(clientName) == "" {
		clientName = "castui"
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("androidtvremote: generar clave: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, fmt.Errorf("androidtvremote: generar serie: %w", err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: clientName},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		DNSNames:              []string{clientName},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("androidtvremote: crear certificado: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("androidtvremote: serializar clave: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	cc, err := parseClientCertificate(string(certPEM) + string(keyPEM))
	if err != nil {
		return nil, err
	}
	return cc, nil
}

func parseClientCertificate(material string) (*clientCertificate, error) {
	var certPEM, keyPEM []byte
	rest := []byte(material)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		switch block.Type {
		case "CERTIFICATE":
			if certPEM == nil {
				certPEM = pem.EncodeToMemory(block)
			}
		case "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY":
			if keyPEM == nil {
				keyPEM = pem.EncodeToMemory(block)
			}
		}
	}
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return nil, errors.New("androidtvremote: material de credencial inválido")
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, errors.New("androidtvremote: material de credencial inválido")
	}
	if len(pair.Certificate) == 0 {
		return nil, errors.New("androidtvremote: material de credencial inválido")
	}
	return &clientCertificate{certPEM: certPEM, keyPEM: keyPEM, tls: pair}, nil
}

func (c *clientCertificate) material() string {
	return string(c.certPEM) + string(c.keyPEM)
}

func (c *clientCertificate) peerKeyNumbers() (modulus, exponent *big.Int, err error) {
	leaf, err := x509.ParseCertificate(c.tls.Certificate[0])
	if err != nil {
		return nil, nil, errors.New("androidtvremote: certificado cliente inválido")
	}
	pub, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, nil, errors.New("androidtvremote: certificado cliente sin clave RSA")
	}
	return pub.N, big.NewInt(int64(pub.E)), nil
}

// serverCertificateNumbers extracts the server RSA public numbers from the
// peer certificate chain of a live TLS connection.
func serverCertificateNumbers(state tls.ConnectionState) (modulus, exponent *big.Int, name, mac string, err error) {
	if len(state.PeerCertificates) == 0 {
		return nil, nil, "", "", errors.New("androidtvremote: el dispositivo no presentó certificado")
	}
	leaf := state.PeerCertificates[0]
	pub, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, nil, "", "", errors.New("androidtvremote: certificado del dispositivo sin clave RSA")
	}
	name, mac = parseTVSubject(leaf)
	return pub.N, big.NewInt(int64(pub.E)), name, mac, nil
}

// parseTVSubject mirrors androidtvremote2._parse_name_and_mac. Observed
// certificate subjects include:
//
//	CN=atvremote/<name>/<name>/<model>/<MAC>
//	dnQualifier=<name>/<name>/<model>/<MAC>,CN=atvremote/<MAC>
func parseTVSubject(cert *x509.Certificate) (name, mac string) {
	cn := cert.Subject.CommonName
	dnq := ""
	for _, a := range cert.Subject.Names {
		if a.Type.String() == "2.5.4.46" { // dnQualifier
			if s, ok := a.Value.(string); ok {
				dnq = s
			}
		}
	}
	cnParts := strings.Split(cn, "/")
	dnParts := strings.Split(dnq, "/")
	if dnq != "" {
		name = dnParts[len(dnParts)-1]
	} else if len(cnParts) > 1 {
		name = cnParts[len(cnParts)-2]
	} else {
		name = cn
	}
	mac = cnParts[len(cnParts)-1]
	return strings.TrimSpace(name), normalizeMAC(mac)
}

func normalizeMAC(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	clean = strings.NewReplacer(":", "", "-", "", ".", "").Replace(clean)
	if len(clean) != 12 {
		return ""
	}
	for i := 0; i < len(clean); i++ {
		c := clean[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return ""
		}
	}
	hw, err := net.ParseMAC(clean[0:2] + ":" + clean[2:4] + ":" + clean[4:6] + ":" + clean[6:8] + ":" + clean[8:10] + ":" + clean[10:12])
	if err != nil {
		return ""
	}
	return strings.ToLower(hw.String())
}
