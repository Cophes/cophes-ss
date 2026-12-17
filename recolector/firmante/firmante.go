// Package firmante lee quien firmo un exe o DLL de Windows (Authenticode).
package firmante

import (
	"bytes"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"os"
)

const maxTabla = 1 << 20

var errFormato = errors.New("no es un PE")

// De devuelve el firmante ("" si el archivo no trae firma incrustada).
func De(ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	cab := make([]byte, 4096)
	n, err := io.ReadFull(f, cab)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	off, tam, err := tablaCertificados(cab[:n])
	if err != nil || tam == 0 {
		return "", err
	}
	if tam > maxTabla {
		return "", errors.New("tabla de certificados demasiado grande")
	}
	tabla := make([]byte, tam)
	if _, err := f.ReadAt(tabla, int64(off)); err != nil {
		return "", err
	}
	return Leer(tabla)
}

// tablaCertificados: posicion y tamano de la tabla de certificados (directorio 4 del PE).
func tablaCertificados(b []byte) (uint32, uint32, error) {
	le := binary.LittleEndian
	if len(b) < 0x40 || b[0] != 'M' || b[1] != 'Z' {
		return 0, 0, errFormato
	}
	pe := int(le.Uint32(b[0x3C:]))
	opt := pe + 24
	if pe < 0x40 || opt+2 > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" {
		return 0, 0, errFormato
	}
	var cuantos, dirs int
	switch le.Uint16(b[opt:]) {
	case 0x10b: // PE32
		cuantos, dirs = opt+92, opt+96
	case 0x20b: // PE32+
		cuantos, dirs = opt+108, opt+112
	default:
		return 0, 0, errFormato
	}
	if dirs+5*8 > len(b) {
		return 0, 0, errFormato
	}
	if le.Uint32(b[cuantos:]) < 5 {
		return 0, 0, nil
	}
	return le.Uint32(b[dirs+32:]), le.Uint32(b[dirs+36:]), nil
}

type contentInfo struct {
	Tipo      asn1.ObjectIdentifier
	Contenido asn1.RawValue `asn1:"explicit,tag:0"`
}

type signedData struct {
	Version      int
	Algoritmos   asn1.RawValue
	Contenido    asn1.RawValue
	Certificados asn1.RawValue `asn1:"optional,tag:0"`
	CRLs         asn1.RawValue `asn1:"optional,tag:1"`
	Firmantes    asn1.RawValue
}

// signerInfo: emisor y serie del certificado del firmante.
type signerInfo struct {
	Version int
	Emisor  struct {
		Nombre asn1.RawValue
		Serie  *big.Int
	}
}

// Leer recibe la tabla de certificados (WIN_CERTIFICATE) y devuelve el nombre del firmante.
func Leer(tabla []byte) (string, error) {
	le := binary.LittleEndian
	for len(tabla) >= 8 {
		largo := int(le.Uint32(tabla))
		if largo < 8 || largo > len(tabla) {
			break
		}
		if le.Uint16(tabla[6:]) == 2 { // WIN_CERT_TYPE_PKCS_SIGNED_DATA
			return pkcs7(tabla[8:largo])
		}
		tabla = tabla[(largo+7)&^7:]
	}
	return "", nil
}

func pkcs7(der []byte) (string, error) {
	var ci contentInfo
	if _, err := asn1.Unmarshal(der, &ci); err != nil {
		return "", err
	}
	var sd signedData
	if _, err := asn1.Unmarshal(ci.Contenido.Bytes, &sd); err != nil {
		return "", err
	}
	var si signerInfo
	if _, err := asn1.Unmarshal(sd.Firmantes.Bytes, &si); err != nil {
		return "", err
	}
	resto := sd.Certificados.Bytes
	for len(resto) > 0 {
		var raw asn1.RawValue
		var err error
		if resto, err = asn1.Unmarshal(resto, &raw); err != nil {
			break
		}
		c, err := x509.ParseCertificate(raw.FullBytes)
		if err != nil || si.Emisor.Serie == nil || c.SerialNumber.Cmp(si.Emisor.Serie) != 0 || !bytes.Equal(c.RawIssuer, si.Emisor.Nombre.FullBytes) {
			continue
		}
		if c.Subject.CommonName != "" {
			return c.Subject.CommonName, nil
		}
		if len(c.Subject.Organization) > 0 {
			return c.Subject.Organization[0], nil
		}
	}
	return "", errors.New("la firma no trae el certificado del firmante")
}
