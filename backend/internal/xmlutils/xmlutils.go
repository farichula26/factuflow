// Package xmlutils provee utilidades de librería estándar para descomprimir ZIPs de CPE/CDR,
// extraer DigestValue (XMLDSig), leer códigos de respuesta de ApplicationResponse y comprimir con gzip.
package xmlutils

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const maxUnzipBytes = 20 << 20 // 20 MiB: límite anti-zip-bomb para CPE/CDR UBL.

// CDRInfo resume la respuesta tributaria contenida en un CDR (ApplicationResponse UBL).
type CDRInfo struct {
	ResponseCode string
	Description  string
	Notes        []string
}

func isZIP(b []byte) bool {
	return len(b) >= 4 && b[0] == 0x50 && b[1] == 0x4b && b[2] == 0x03 && b[3] == 0x04
}

// UnwrapXML devuelve los bytes XML contenidos en raw (extrae el primer .xml si raw es un archivo ZIP).
func UnwrapXML(raw []byte) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("contenido XML vacío")
	}
	if !isZIP(raw) {
		return raw, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("abrir zip: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Ext(f.Name), ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("abrir entrada zip %s: %w", f.Name, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxUnzipBytes+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("leer entrada zip %s: %w", f.Name, err)
		}
		if len(data) > maxUnzipBytes {
			return nil, fmt.Errorf("entrada zip %s excede límite de %d bytes", f.Name, maxUnzipBytes)
		}
		return data, nil
	}
	return nil, errors.New("zip sin archivo .xml")
}

// ExtractDigestValue extrae el texto del primer elemento <DigestValue> (XMLDSig) de un XML firmado.
func ExtractDigestValue(rawXML []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(rawXML))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", errors.New("el XML no contiene ds:DigestValue")
		}
		if err != nil {
			return "", fmt.Errorf("parsear XML: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "DigestValue" {
			continue
		}
		var val string
		if err := dec.DecodeElement(&val, &se); err != nil {
			return "", fmt.Errorf("leer DigestValue: %w", err)
		}
		val = strings.TrimSpace(val)
		if val == "" {
			return "", errors.New("ds:DigestValue vacío")
		}
		return val, nil
	}
}

// ReadCDR detecta si raw es .zip o .xml, extrae el ApplicationResponse y lee ResponseCode, Description y Note(s).
func ReadCDR(raw []byte) (CDRInfo, string, error) {
	ext := ".xml"
	if isZIP(raw) {
		ext = ".zip"
	}
	xmlBytes, err := UnwrapXML(raw)
	if err != nil {
		return CDRInfo{}, "", fmt.Errorf("desenvolver CDR: %w", err)
	}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var info CDRInfo
	var stack []string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return CDRInfo{}, "", fmt.Errorf("parsear CDR XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
			switch {
			case t.Name.Local == "ResponseCode" && len(stack) >= 2 && stack[len(stack)-2] == "Response":
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return CDRInfo{}, "", fmt.Errorf("leer ResponseCode: %w", err)
				}
				stack = stack[:len(stack)-1]
				if info.ResponseCode == "" {
					info.ResponseCode = strings.TrimSpace(v)
				}
			case t.Name.Local == "Description" && len(stack) >= 2 && stack[len(stack)-2] == "Response":
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return CDRInfo{}, "", fmt.Errorf("leer Description: %w", err)
				}
				stack = stack[:len(stack)-1]
				if info.Description == "" {
					info.Description = strings.TrimSpace(v)
				}
			case t.Name.Local == "Note":
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return CDRInfo{}, "", fmt.Errorf("leer Note: %w", err)
				}
				stack = stack[:len(stack)-1]
				if v = strings.TrimSpace(v); v != "" {
					info.Notes = append(info.Notes, v)
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if info.ResponseCode == "" && info.Description == "" {
		return CDRInfo{}, "", errors.New("CDR sin elemento Response válido")
	}
	return info, ext, nil
}

// GzipCompress comprime data usando gzip.
func GzipCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return nil, fmt.Errorf("comprimir gzip: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("cerrar gzip: %w", err)
	}
	return buf.Bytes(), nil
}

// GzipDecompress descomprime gz con un límite máximo de seguridad de 20 MiB.
func GzipDecompress(gz []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("abrir gzip: %w", err)
	}
	defer zr.Close()
	data, err := io.ReadAll(io.LimitReader(zr, maxUnzipBytes+1))
	if err != nil {
		return nil, fmt.Errorf("leer gzip: %w", err)
	}
	if len(data) > maxUnzipBytes {
		return nil, fmt.Errorf("contenido descomprimido excede límite de %d bytes", maxUnzipBytes)
	}
	return data, nil
}

// SHA256Hex devuelve el digest SHA-256 en hexadecimal minúsculas.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
