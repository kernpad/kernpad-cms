// Command kpkgtool signs and verifies Kernpad plugin packages (.kpkg).
//
//	k pkgtool keygen                      # prints a fresh Ed25519 keypair
//	kpkgtool sign -key <priv-hex> in.kpkg out.kpkg
//	kpkgtool verify -key <pub-hex> in.kpkg
//
// The signature covers sha256(plugin.wasm); the signed value lives in
// manifest.yaml as `signature` (base64). Install the public key in
// 后台 → 插件 → 信任公钥 to make Kernpad enforce it.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"time"

	"gopkg.in/yaml.v3"

	"kernpad/internal/plugin"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		pub, priv, err := plugin.GenerateKey()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("public:  %s\nprivate: %s\n", pub, priv)
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		key := fs.String("key", "", "Ed25519 private key (hex)")
		_ = fs.Parse(os.Args[2:])
		if *key == "" || fs.NArg() != 2 {
			usage()
		}
		if err := sign(*key, fs.Arg(0), fs.Arg(1)); err != nil {
			fatal(err)
		}
		fmt.Println("signed", fs.Arg(1))
	case "verify":
		fl := flag.NewFlagSet("verify", flag.ExitOnError)
		key := fl.String("key", "", "Ed25519 public key (hex)")
		_ = fl.Parse(os.Args[2:])
		if *key == "" || fl.NArg() != 1 {
			usage()
		}
		if err := verify(*key, fl.Arg(0)); err != nil {
			fatal(err)
		}
		fmt.Println("signature OK")
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: kpkgtool keygen | sign -key <priv> in.kpkg out.kpkg | verify -key <pub> in.kpkg")
	os.Exit(2)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

type manifest struct {
	ID        string `yaml:"id"`
	Name      string `yaml:"name"`
	Version   string `yaml:"version"`
	API       int    `yaml:"api"`
	Entry     string `yaml:"entry"`
	Checksum  string `yaml:"checksum"`
	Signature string `yaml:"signature"`
}

func readPackage(file string) ([]byte, map[string][]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("not a zip: %w", err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, nil, err
		}
		files[path.Clean(f.Name)] = b
	}
	return data, files, nil
}

func sign(privHex, in, out string) error {
	privRaw := mustHex(privHex, ed25519.PrivateKeySize)
	priv := ed25519.PrivateKey(privRaw)
	_, files, err := readPackage(in)
	if err != nil {
		return err
	}
	wasm, ok := files["plugin.wasm"]
	if !ok {
		return fmt.Errorf("package has no plugin.wasm")
	}
	mfRaw, ok := files["manifest.yaml"]
	if !ok {
		return fmt.Errorf("package has no manifest.yaml")
	}
	var mf manifest
	if err := yaml.Unmarshal(mfRaw, &mf); err != nil {
		return err
	}
	mf.Signature = plugin.SignWasm(priv, wasm)
	newMf, err := yaml.Marshal(mf)
	if err != nil {
		return err
	}
	files["manifest.yaml"] = newMf

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := w.Write(content); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

func verify(pubHex, file string) error {
	pub, err := plugin.ParseTrustKey(pubHex)
	if err != nil {
		return err
	}
	_, files, err := readPackage(file)
	if err != nil {
		return err
	}
	wasm, ok := files["plugin.wasm"]
	if !ok {
		return fmt.Errorf("package has no plugin.wasm")
	}
	var mf manifest
	if err := yaml.Unmarshal(files["manifest.yaml"], &mf); err != nil {
		return err
	}
	if mf.Signature == "" {
		return fmt.Errorf("package is not signed")
	}
	return plugin.VerifySignature(pub, mf.Signature, wasm)
}

func mustHex(s string, size int) []byte {
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != size {
		fatal(fmt.Errorf("invalid hex key"))
	}
	return raw
}
