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
	if filepath.Base(os.Args[0]) == "fixture-lego" {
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
	var directory, name string
	var domains []string
	for index := 0; index+1 < len(arguments); index++ {
		switch arguments[index] {
		case "--path":
			directory = arguments[index+1]
		case "--cert.name":
			name = arguments[index+1]
		case "--domains":
			domains = append(domains, arguments[index+1])
		}
	}
	if directory == "" || name == "" || len(domains) == 0 {
		return fmt.Errorf("missing offline fixture arguments")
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
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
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
	certificates := filepath.Join(directory, "certificates")
	accounts := filepath.Join(directory, "accounts")
	for _, path := range []string{certificates, accounts} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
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
	account, err := os.OpenFile(filepath.Join(accounts, "offline.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = account.WriteString(`{"offline":true}`)
		account.Close()
	}
	if err != nil && !os.IsExist(err) {
		return err
	}
	file, err := os.OpenFile(filepath.Join(os.Getenv("MANAGER_DATA_DIR"), "lego-calls"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = fmt.Fprintln(file, "offline")
	return err
}
