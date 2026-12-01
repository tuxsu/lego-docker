package certificate

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/storage"
)

var ErrPolicy = errors.New("certificate does not satisfy current policy")
var ErrSchema = errors.New("unsupported certificate state schema")

var outputNames = []string{"cert.pem", "chain.pem", "fullchain.pem", "privkey.pem", "combined.pem"}

type Metadata struct {
	SchemaVersion int               `json:"schema_version"`
	Name          string            `json:"name"`
	Server        string            `json:"server"`
	CA            CAIdentity        `json:"ca"`
	Domains       []string          `json:"domains"`
	KeyType       string            `json:"key_type"`
	NotBefore     time.Time         `json:"not_before"`
	NotAfter      time.Time         `json:"not_after"`
	Fingerprint   string            `json:"fingerprint"`
	Files         map[string]string `json:"files"`
}

type CAIdentity struct {
	Name   string `json:"name"`
	Server string `json:"server"`
	Email  string `json:"email"`
}

func SelectedCA(policy config.Certificate) CAIdentity {
	identity := policy.AccountIdentity()
	return CAIdentity{Name: identity.Name(), Server: identity.Server(), Email: identity.Email()}
}

func (metadata Metadata) MatchesCA(policy config.Certificate) bool {
	return metadata.SchemaVersion == 2 && metadata.CA == SelectedCA(policy) && metadata.CA.Name != ""
}

func (metadata Metadata) MatchesPolicy(policy config.Certificate) bool {
	domains := slices.Clone(policy.Domains)
	slices.Sort(domains)
	return metadata.MatchesCA(policy) && metadata.KeyType == policy.KeyType &&
		slices.Equal(metadata.Domains, domains)
}

func NativeName(name, keyType string) string {
	return name + "." + keyType
}

type Snapshot struct {
	Metadata Metadata
	Files    map[string][]byte
}

func Parse(policy config.Certificate, certificatePEM, issuerPEM, privatePEM []byte, now time.Time) (*Snapshot, error) {
	return parse(policy, certificatePEM, issuerPEM, privatePEM, now, true)
}

func parse(policy config.Certificate, certificatePEM, issuerPEM, privatePEM []byte, now time.Time, enforcePolicy bool) (*Snapshot, error) {
	certificates, err := parseCertificates(append(bytes.Clone(certificatePEM), issuerPEM...))
	if err != nil {
		return nil, err
	}
	if len(certificates) < 2 || certificates[0].IsCA {
		return nil, fmt.Errorf("a leaf certificate and issuer chain are required")
	}
	leaf := certificates[0]
	domains := slices.Clone(leaf.DNSNames)
	expected := slices.Clone(policy.Domains)
	slices.Sort(domains)
	slices.Sort(expected)
	firstValid, lastValid := leaf.NotBefore, leaf.NotAfter
	for index, current := range certificates {
		if current.NotBefore.After(firstValid) {
			firstValid = current.NotBefore
		}
		if current.NotAfter.Before(lastValid) {
			lastValid = current.NotAfter
		}
		if index+1 < len(certificates) {
			if err := current.CheckSignatureFrom(certificates[index+1]); err != nil {
				return nil, fmt.Errorf("certificate chain is out of order or has an invalid signature")
			}
		}
	}
	if !firstValid.Before(lastValid) {
		return nil, fmt.Errorf("certificate chain has no common validity period")
	}
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(certificates[len(certificates)-1])
	for _, current := range certificates[1 : len(certificates)-1] {
		intermediates.AddCert(current)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, CurrentTime: firstValid}); err != nil {
		return nil, fmt.Errorf("certificate chain cannot be verified: %w", err)
	}
	block, rest := pem.Decode(privatePEM)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || len(block.Headers) != 0 ||
		!bytes.HasPrefix(bytes.TrimSpace(privatePEM), []byte("-----BEGIN "+block.Type+"-----")) {
		return nil, fmt.Errorf("private key must contain exactly one unencrypted PEM block")
	}
	var privateKey any
	switch block.Type {
	case "PRIVATE KEY":
		privateKey, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		privateKey, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		privateKey, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, fmt.Errorf("unsupported private key PEM")
	}
	if err != nil {
		return nil, fmt.Errorf("invalid private key")
	}
	signer, ok := privateKey.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("unsupported private key")
	}
	publicDER, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil || !bytes.Equal(publicDER, leaf.RawSubjectPublicKeyInfo) {
		return nil, fmt.Errorf("certificate and private key do not match")
	}
	actualKeyType := ""
	switch key := privateKey.(type) {
	case *ecdsa.PrivateKey:
		actualKeyType = "ec" + strconv.Itoa(key.Curve.Params().BitSize)
	case *rsa.PrivateKey:
		if err := key.Validate(); err != nil {
			return nil, fmt.Errorf("invalid RSA private key")
		}
		actualKeyType = "rsa" + strconv.Itoa(key.N.BitLen())
	}
	if len(leaf.IPAddresses)+len(leaf.EmailAddresses)+len(leaf.URIs) != 0 {
		return nil, fmt.Errorf("unsupported non-DNS SAN")
	}
	if enforcePolicy && !slices.Equal(domains, expected) {
		return nil, fmt.Errorf("%w: SAN set differs", ErrPolicy)
	}
	if enforcePolicy && (now.Before(firstValid) || !now.Before(lastValid)) {
		return nil, fmt.Errorf("%w: certificate is outside its validity period", ErrPolicy)
	}
	if enforcePolicy && actualKeyType != policy.KeyType {
		return nil, fmt.Errorf("%w: key type differs", ErrPolicy)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	var chainPEM []byte
	for _, current := range certificates[1:] {
		chainPEM = append(chainPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: current.Raw})...)
	}
	keyPEM := pem.EncodeToMemory(block)
	fullchain := append(bytes.Clone(leafPEM), chainPEM...)
	snapshot := &Snapshot{
		Metadata: Metadata{
			SchemaVersion: 2, Name: policy.Name, Server: policy.Server, CA: SelectedCA(policy), Domains: domains, KeyType: actualKeyType,
			NotBefore: leaf.NotBefore.UTC(), NotAfter: leaf.NotAfter.UTC(), Files: make(map[string]string),
		},
		Files: map[string][]byte{
			"cert.pem": leafPEM, "chain.pem": chainPEM, "fullchain.pem": fullchain,
			"privkey.pem": keyPEM, "combined.pem": append(bytes.Clone(fullchain), keyPEM...),
		},
	}
	fingerprint := sha256.New()
	for _, name := range outputNames {
		digest := sha256.Sum256(snapshot.Files[name])
		snapshot.Metadata.Files[name] = hex.EncodeToString(digest[:])
		_, _ = fingerprint.Write(digest[:])
	}
	snapshot.Metadata.Fingerprint = hex.EncodeToString(fingerprint.Sum(nil))
	return snapshot, nil
}

func parseCertificates(data []byte) ([]*x509.Certificate, error) {
	var certificates []*x509.Certificate
	seen := make(map[string]bool)
	for len(bytes.TrimSpace(data)) != 0 {
		if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, fmt.Errorf("invalid certificate PEM")
		}
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, fmt.Errorf("invalid certificate PEM")
		}
		current, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("invalid certificate DER")
		}
		if !seen[string(current.Raw)] {
			seen[string(current.Raw)] = true
			certificates = append(certificates, current)
		}
		data = rest
	}
	return certificates, nil
}

func ReadFile(path string) ([]byte, error) {
	if err := storage.EnsureDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, fmt.Errorf("certificate material must be a regular file under 4 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
	if err != nil || len(data) > 4<<20 {
		return nil, fmt.Errorf("certificate material cannot be read or is too large")
	}
	return data, nil
}

func ReadNative(directory string, policy config.Certificate, now time.Time) (*Snapshot, error) {
	return readNative(directory, policy, now, true)
}

func InspectNative(directory string, policy config.Certificate, now time.Time) (*Metadata, error) {
	snapshot, err := readNative(directory, policy, now, false)
	if err != nil {
		return nil, err
	}
	return &snapshot.Metadata, nil
}

func readNative(directory string, policy config.Certificate, now time.Time, enforcePolicy bool) (*Snapshot, error) {
	name := NativeName(policy.Name, policy.KeyType)
	certificatePEM, err := ReadFile(filepath.Join(directory, name+".crt"))
	if err != nil {
		return nil, err
	}
	privatePEM, err := ReadFile(filepath.Join(directory, name+".key"))
	if err != nil {
		return nil, err
	}
	issuerPEM, err := ReadFile(filepath.Join(directory, name+".issuer.crt"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return parse(policy, certificatePEM, issuerPEM, privatePEM, now, enforcePolicy)
}

type Store struct {
	root   string
	policy config.Certificate
}

func NewStore(root string, policy config.Certificate) *Store {
	return &Store{root: root, policy: policy}
}

func (store *Store) statePath(name string) string {
	return filepath.Join(store.root, "state", store.policy.Name, name)
}

func (store *Store) readPublished(now time.Time, enforcePolicy bool) (*Snapshot, error) {
	var metadata Metadata
	if err := storage.ReadJSON(store.statePath("certificate.json"), &metadata); err != nil {
		return nil, err
	}
	if metadata.SchemaVersion != 1 && metadata.SchemaVersion != 2 {
		return nil, ErrSchema
	}
	policy := config.Certificate{Name: metadata.Name, Server: metadata.Server, KeyType: metadata.KeyType, Domains: metadata.Domains}
	directory := filepath.Join(store.root, "certificates", store.policy.Name)
	certificatePEM, err := ReadFile(filepath.Join(directory, "cert.pem"))
	if err != nil {
		return nil, err
	}
	issuerPEM, err := ReadFile(filepath.Join(directory, "chain.pem"))
	if err != nil {
		return nil, err
	}
	privatePEM, err := ReadFile(filepath.Join(directory, "privkey.pem"))
	if err != nil {
		return nil, err
	}
	snapshot, err := parse(policy, certificatePEM, issuerPEM, privatePEM, now, enforcePolicy)
	if err != nil {
		return nil, err
	}
	snapshot.Metadata.SchemaVersion, snapshot.Metadata.CA = metadata.SchemaVersion, metadata.CA
	if metadata.Name != store.policy.Name || !reflect.DeepEqual(snapshot.Metadata, metadata) {
		return nil, fmt.Errorf("certificate state fingerprint does not match materials")
	}
	for _, name := range outputNames {
		data, err := ReadFile(filepath.Join(directory, name))
		if err != nil || !bytes.Equal(data, snapshot.Files[name]) {
			return nil, fmt.Errorf("published %s does not match certificate state", name)
		}
	}
	return snapshot, nil
}

func (store *Store) readRecovery(now time.Time, enforcePolicy bool) (*Snapshot, error) {
	data, err := ReadFile(store.statePath("recovery.pem"))
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "LEGO MANAGER RECOVERY" {
		return nil, fmt.Errorf("invalid recovery metadata")
	}
	var metadata Metadata
	if err := json.Unmarshal(block.Bytes, &metadata); err != nil ||
		(metadata.SchemaVersion != 1 && metadata.SchemaVersion != 2) || metadata.Name != store.policy.Name {
		return nil, fmt.Errorf("invalid recovery identity or schema")
	}
	var certificatePEM, privatePEM []byte
	for len(bytes.TrimSpace(rest)) != 0 {
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, fmt.Errorf("invalid recovery PEM")
		}
		if block.Type == "CERTIFICATE" {
			certificatePEM = append(certificatePEM, pem.EncodeToMemory(block)...)
		} else {
			privatePEM = append(privatePEM, pem.EncodeToMemory(block)...)
		}
	}
	snapshot, err := parse(config.Certificate{
		Name: metadata.Name, Server: metadata.Server, KeyType: metadata.KeyType, Domains: metadata.Domains,
	}, certificatePEM, nil, privatePEM, now, enforcePolicy)
	if err != nil {
		return nil, err
	}
	snapshot.Metadata.SchemaVersion, snapshot.Metadata.CA = metadata.SchemaVersion, metadata.CA
	if !reflect.DeepEqual(metadata, snapshot.Metadata) {
		return nil, fmt.Errorf("recovery fingerprint does not match materials")
	}
	return snapshot, nil
}

func (store *Store) Recover(nativeDirectory string, now time.Time) (*Snapshot, error) {
	if err := store.checkSchema(); err != nil {
		return nil, err
	}
	native, nativeError := ReadNative(nativeDirectory, store.policy, now)
	if nativeError == nil {
		return native, store.Publish(native, now)
	}
	published, publishedError := store.readPublished(now, true)
	if publishedError == nil && published.Metadata.MatchesPolicy(store.policy) {
		return published, nil
	}
	recovery, recoveryError := store.readRecovery(now, true)
	if recoveryError == nil && recovery.Metadata.MatchesPolicy(store.policy) {
		return recovery, store.Publish(recovery, now)
	}
	return nil, errors.Join(nativeError, publishedError, recoveryError)
}

func (store *Store) saveRecovery(snapshot *Snapshot) error {
	metadata, err := json.Marshal(snapshot.Metadata)
	if err != nil {
		return err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "LEGO MANAGER RECOVERY", Bytes: metadata})
	data = append(data, snapshot.Files["combined.pem"]...)
	return storage.WriteFile(store.statePath("recovery.pem"), data, 0600)
}

func (store *Store) Publish(snapshot *Snapshot, now time.Time) error {
	if err := store.checkSchema(); err != nil {
		return err
	}
	previous, _ := store.readPublished(now, true)
	if previous != nil && reflect.DeepEqual(previous.Metadata, snapshot.Metadata) {
		return nil
	}
	if previous == nil {
		previous, _ = store.readRecovery(now, true)
	}
	backup := previous
	if backup == nil {
		backup = snapshot
	}
	if err := store.saveRecovery(backup); err != nil {
		return fmt.Errorf("save recovery copy: %w", err)
	}
	if err := store.writePublished(snapshot); err != nil {
		if previous != nil {
			err = errors.Join(err, store.writePublished(previous))
		}
		return fmt.Errorf("publish certificate (recovery copy retained): %w", err)
	}
	return store.saveRecovery(snapshot)
}

func (store *Store) checkSchema() error {
	var envelope struct {
		SchemaVersion json.RawMessage `json:"schema_version"`
	}
	err := storage.ReadJSON(store.statePath("certificate.json"), &envelope)
	if err != nil && len(envelope.SchemaVersion) == 0 {
		return nil
	}
	var version int
	if json.Unmarshal(envelope.SchemaVersion, &version) != nil || (version != 1 && version != 2) {
		return ErrSchema
	}
	return nil
}

func (store *Store) Inspect(nativeDirectory string, now time.Time) (*Metadata, error) {
	if err := store.checkSchema(); err != nil {
		return nil, err
	}
	published, publishedError := store.readPublished(now, false)
	if publishedError == nil && !published.Metadata.MatchesCA(store.policy) {
		return &published.Metadata, nil
	}
	native, nativeError := readNative(nativeDirectory, store.policy, now, false)
	if nativeError == nil {
		return &native.Metadata, nil
	}
	if publishedError == nil {
		return &published.Metadata, nil
	}
	recovery, recoveryError := store.readRecovery(now, false)
	if recoveryError == nil {
		return &recovery.Metadata, nil
	}
	if errors.Is(nativeError, os.ErrNotExist) && errors.Is(publishedError, os.ErrNotExist) && errors.Is(recoveryError, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	return nil, errors.Join(nativeError, publishedError, recoveryError)
}

func (store *Store) writePublished(snapshot *Snapshot) error {
	directory := filepath.Join(store.root, "certificates", store.policy.Name)
	for _, name := range outputNames {
		mode := os.FileMode(0644)
		if strings.Contains(name, "key") || name == "combined.pem" {
			mode = 0600
		}
		if err := storage.WriteFile(filepath.Join(directory, name), snapshot.Files[name], mode); err != nil {
			return err
		}
	}
	return storage.WriteJSON(store.statePath("certificate.json"), snapshot.Metadata)
}
