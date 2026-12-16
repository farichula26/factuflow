package xmlutils

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

const sampleSignedXML = `<?xml version="1.0" encoding="UTF-8"?>
<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
         xmlns:ext="urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2"
         xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
  <ext:UBLExtensions>
    <ext:UBLExtension>
      <ext:ExtensionContent>
        <ds:Signature>
          <ds:SignedInfo>
            <ds:Reference URI="">
              <ds:DigestValue>abc123XYZ==  </ds:DigestValue>
            </ds:Reference>
          </ds:SignedInfo>
        </ds:Signature>
      </ext:ExtensionContent>
    </ext:UBLExtension>
  </ext:UBLExtensions>
</Invoice>`

const sampleCDRXML = `<?xml version="1.0" encoding="UTF-8"?>
<ar:ApplicationResponse xmlns:ar="urn:oasis:names:specification:ubl:schema:xsd:ApplicationResponse-2"
                        xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"
                        xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2">
  <cbc:Note>4252 - El tipo de moneda debe coincidir</cbc:Note>
  <cac:DocumentResponse>
    <cac:Response>
      <cbc:ResponseCode>0</cbc:ResponseCode>
      <cbc:Description>La Factura numero F001-00000001, ha sido aceptada</cbc:Description>
    </cac:Response>
  </cac:DocumentResponse>
</ar:ApplicationResponse>`

func makeZIP(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnwrapAndExtractDigest(t *testing.T) {
	plain, err := UnwrapXML([]byte(sampleSignedXML))
	if err != nil || string(plain) != sampleSignedXML {
		t.Fatalf("UnwrapXML plano falló: %v", err)
	}
	zipped := makeZIP(t, "20100070970-01-F001-00000001.xml", []byte(sampleSignedXML))
	unwrapped, err := UnwrapXML(zipped)
	if err != nil || string(unwrapped) != sampleSignedXML {
		t.Fatalf("UnwrapXML zip falló: %v", err)
	}
	dig, err := ExtractDigestValue(unwrapped)
	if err != nil || dig != "abc123XYZ==" {
		t.Fatalf("ExtractDigestValue = %q, err=%v", dig, err)
	}
	if _, err := UnwrapXML([]byte("PK\x03\x04corrupto")); err == nil {
		t.Fatal("esperaba error en zip corrupto")
	}
	zipSinXML := makeZIP(t, "dummy.txt", []byte("hola"))
	if _, err := UnwrapXML(zipSinXML); err == nil {
		t.Fatal("esperaba error en zip sin xml")
	}
}

func TestReadCDR(t *testing.T) {
	info, ext, err := ReadCDR([]byte(sampleCDRXML))
	if err != nil {
		t.Fatal(err)
	}
	if ext != ".xml" || info.ResponseCode != "0" || !strings.Contains(info.Description, "aceptada") || len(info.Notes) != 1 {
		t.Fatalf("CDR xml: ext=%s info=%+v", ext, info)
	}

	zipCDR := makeZIP(t, "R-20100070970-01-F001-00000001.xml", []byte(sampleCDRXML))
	info2, ext2, err := ReadCDR(zipCDR)
	if err != nil {
		t.Fatal(err)
	}
	if ext2 != ".zip" || info2.ResponseCode != "0" || len(info2.Notes) != 1 {
		t.Fatalf("CDR zip: ext=%s info=%+v", ext2, info2)
	}
}

func TestGzipYSHA256(t *testing.T) {
	raw := []byte(sampleSignedXML)
	gz, err := GzipCompress(raw)
	if err != nil {
		t.Fatal(err)
	}
	back, err := GzipDecompress(gz)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, back) {
		t.Fatal("roundtrip gzip no coincide")
	}
	if got := SHA256Hex([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("SHA256Hex = %q", got)
	}
}
