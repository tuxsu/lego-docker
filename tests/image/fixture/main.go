package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func record(name, text string) {
	file, err := os.OpenFile(filepath.Join("/data", name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	defer file.Close()
	if err := file.Chmod(0644); err != nil {
		panic(err)
	}
	if _, err := fmt.Fprintln(file, text); err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--fixture-orphan":
			time.Sleep(200 * time.Millisecond)
			return
		case "--fixture-parent":
			child := exec.Command(os.Args[0], "--fixture-orphan")
			if err := child.Start(); err != nil {
				panic(err)
			}
			record("orphan-pids", strconv.Itoa(child.Process.Pid))
			return
		case "--fixture-child":
			signals := make(chan os.Signal, 1)
			signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
			record("child-ready", strconv.Itoa(os.Getpid()))
			<-signals
			record("child-stopped", strconv.Itoa(os.Getpid()))
			return
		case "--fixture-inspect":
			entries, err := os.ReadDir("/proc")
			if err != nil {
				panic(err)
			}
			for _, entry := range entries {
				status, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "status"))
				if err == nil && strings.Contains(string(status), "State:\tZ") {
					fmt.Fprintln(os.Stderr, string(status))
					os.Exit(1)
				}
			}
			return
		}
	}
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "fixture-lego" {
		if os.Getenv("FIXTURE_LEGO_WAIT") == "1" {
			child := exec.Command("/proc/self/exe", "--fixture-child")
			if err := child.Start(); err != nil {
				panic(err)
			}
			record("lego-pid", strconv.Itoa(os.Getpid()))
			for {
				time.Sleep(time.Second)
			}
		}
		if err := issueOffline(os.Args[1:]); err != nil {
			panic(err)
		}
		return
	}
	arguments, err := json.Marshal(os.Args[1:])
	if err != nil {
		panic(err)
	}
	record("argv.jsonl", string(arguments))
	record("manager-pids", strconv.Itoa(os.Getpid()))
	if os.Getenv("FIXTURE_ACTION") == "exit" {
		code, err := strconv.Atoi(os.Getenv("FIXTURE_EXIT"))
		if err != nil {
			panic(err)
		}
		os.Exit(code)
	}
	if os.Getenv("FIXTURE_ACTION") == "verify-argv" {
		expected, err := os.ReadFile("/data/expected.json")
		var decoded []string
		if err != nil || json.Unmarshal(expected, &decoded) != nil || !slices.Equal(decoded, os.Args[1:]) {
			panic(fmt.Sprintf("argv mismatch: %s; expected %s; read: %v", arguments, expected, err))
		}
		os.Exit(0)
	}
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	child := exec.Command(os.Args[0], "--fixture-child")
	if err := child.Start(); err != nil {
		panic(err)
	}
	parent := exec.Command(os.Args[0], "--fixture-parent")
	if err := parent.Run(); err != nil {
		panic(err)
	}
	record("ready", strconv.Itoa(os.Getpid()))
	for delivered := range signals {
		if delivered == syscall.SIGHUP {
			record("hup", strconv.Itoa(os.Getpid()))
			continue
		}
		if os.Getenv("FIXTURE_ACTION") == "stall-on-stop" {
			for {
				time.Sleep(time.Second)
			}
		}
		if err := child.Process.Signal(syscall.SIGTERM); err != nil {
			panic(err)
		}
		if err := child.Wait(); err != nil {
			panic(err)
		}
		record("stopped", delivered.String())
		return
	}
}

func issueOffline(arguments []string) error {
	var directory, name, accountID, email, server string
	var curve elliptic.Curve
	var domains []string
	force := slices.Contains(arguments, "--renew-force")
	for index := 0; index+1 < len(arguments); index++ {
		switch arguments[index] {
		case "--path":
			directory = arguments[index+1]
		case "--cert.name":
			name = arguments[index+1]
		case "--domains":
			domains = append(domains, arguments[index+1])
		case "--account-id":
			accountID = arguments[index+1]
		case "--email":
			email = arguments[index+1]
		case "--server":
			server = arguments[index+1]
		case "--key-type":
			switch arguments[index+1] {
			case "EC256":
				curve = elliptic.P256()
			case "EC384":
				curve = elliptic.P384()
			}
		}
	}
	if directory == "" || name == "" || len(domains) == 0 || accountID == "" || email == "" || server == "" || curve == nil {
		return fmt.Errorf("missing offline fixture arguments")
	}
	address, err := url.Parse(server)
	if err != nil || address.Host == "" {
		return fmt.Errorf("invalid offline fixture server")
	}
	host := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(address.Host)
	account := filepath.Join(directory, "accounts", host, accountID)
	if err := os.MkdirAll(account, 0700); err != nil {
		return err
	}
	accountFile := filepath.Join(account, "account.json")
	if _, err := os.Stat(accountFile); os.IsNotExist(err) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		encoded, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(account, accountID+".key"),
			pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}), 0600); err != nil {
			return err
		}
		record, err := json.Marshal(map[string]any{
			"id": accountID, "email": email, "server": server,
			"registration": map[string]string{"accountURL": address.Scheme + "://" + address.Host + "/account/offline", "status": "valid"},
		})
		if err != nil {
			return err
		}
		if err := os.WriteFile(accountFile, record, 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(os.Getenv("MANAGER_DATA_DIR"), "lego-calls"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeError := fmt.Fprintln(file, "offline")
	closeError := file.Close()
	if writeError != nil {
		return writeError
	}
	if closeError != nil {
		return closeError
	}
	certificates := filepath.Join(directory, "certificates")
	if _, err := os.Stat(filepath.Join(certificates, name+".crt")); err == nil && !force {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	issuer := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Offline image fixture"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuer, issuer, &issuerKey.PublicKey, issuerKey)
	if err != nil {
		return err
	}
	leafKey, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		return err
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: domains, NotBefore: issuer.NotBefore, NotAfter: issuer.NotAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, issuer, &leafKey.PublicKey, issuerKey)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(certificates, 0700); err != nil {
		return err
	}
	for suffix, material := range map[string][]byte{
		".crt":        pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		".issuer.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuerDER}),
		".key":        pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	} {
		if err := os.WriteFile(filepath.Join(certificates, name+suffix), material, 0600); err != nil {
			return err
		}
	}
	return nil
}
