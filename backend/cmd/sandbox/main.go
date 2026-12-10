// Command sandbox envía casos de prueba al sandbox DESARROLLO de APISUNAT para descubrir y
// validar el documentBody. Herramienta de desarrollo: no forma parte del binario de la API.
//
//	cd backend && go run ./cmd/sandbox -caso factura_gravado_simple [-dry] [-fixture] [-numero N]
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/provider/apisunat"
	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func item(desc, cant, vu, desc2 string, af domain.Afectacion) domain.Item {
	it := domain.Item{Descripcion: desc, Unidad: "NIU", Cantidad: d(cant), ValorUnitario: d(vu), Afectacion: af}
	if desc2 != "" {
		it.Descuento = d(desc2)
	}
	return it
}

var clienteRUC = domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "CLIENTE DE PRUEBA S.A.C."}

var lima = time.FixedZone("PET", -5*3600)

// cuotas arma cuotas que vencen a +30, +60… días de hoy (Lima).
func cuotas(montos ...string) []domain.Cuota {
	var cs []domain.Cuota
	for i, m := range montos {
		cs = append(cs, domain.Cuota{Numero: i + 1, Monto: d(m), Vencimiento: time.Now().In(lima).AddDate(0, 0, 30*(i+1))})
	}
	return cs
}

func servicio(desc string) []domain.Item {
	return []domain.Item{item(desc, "1", "1000.00", "", domain.AfectacionGravado)}
}

// Los mismos casos se reconstruyen en ubl_test.go contra los fixtures.
var casos = map[string]func() domain.Comprobante{
	"credito_cuotas": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Credito", Cliente: clienteRUC,
			Cuotas: cuotas("500.00", "680.00"), Items: servicio("SERVICIO AL CREDITO")}
	},
	"detraccion": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Credito", Cliente: clienteRUC,
			// Cuenta BN ficticia: el sandbox no la valida contra el Banco de la Nación.
			Detraccion: &domain.Detraccion{Codigo: "037", Porcentaje: d("12"), CuentaBN: "00-000-000000", MedioPago: "001"},
			Cuotas:     cuotas("500.00", "538.00"), Items: servicio("SERVICIO SUJETO A DETRACCION")}
	},
	"retencion": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Retencion: &domain.Retencion{Porcentaje: d("3")}, Items: servicio("SERVICIO SUJETO A RETENCION")}
	},
	"percepcion": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Percepcion: &domain.Percepcion{Codigo: "51", Porcentaje: d("2")}, Items: servicio("PRODUCTO SUJETO A PERCEPCION")}
	},
	"nota_credito": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01"},
			Items:      []domain.Item{item("PRODUCTO A", "2", "100.00", "", domain.AfectacionGravado), item("PRODUCTO B", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"nota_debito": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaDebito, Serie: "FD01", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 2, MotivoCodigo: "02"},
			Items:      []domain.Item{item("AUMENTO EN EL VALOR", "1", "10.00", "", domain.AfectacionGravado)}}
	},
	"cantidad_fraccional": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A GRANEL", "2.5", "33.333333", "", domain.AfectacionGravado)}}
	},
	"caracteres_xml": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "A & B <S.A.C.>"},
			Items:   []domain.Item{item("CAÑO PVC CODO 90°", "1", "10.00", "", domain.AfectacionGravado)}}
	},
	"boleta_sin_doc": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "CLIENTES VARIOS"},
			Items:   []domain.Item{item("VENTA MENOR", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"factura_gravado_simple": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A", "2", "100.00", "", domain.AfectacionGravado), item("PRODUCTO B", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"boleta_gravado": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "CLIENTE BOLETA"},
			Items:   []domain.Item{item("SERVICIO", "1", "100.00", "", domain.AfectacionGravado)}}
	},
	"mixto_descuentos": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			DescuentoGlobal: d("10.00"),
			Items: []domain.Item{item("GRAVADO CON DESCUENTO", "1", "100.00", "10.00", domain.AfectacionGravado),
				item("EXONERADO", "1", "100.00", "", domain.AfectacionExonerado), item("INAFECTO", "1", "50.00", "", domain.AfectacionInafecto)}}
	},
	"usd": func() domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado",
			Cliente: clienteRUC, Items: []domain.Item{item("PRODUCTO USD", "2", "50.00", "", domain.AfectacionGravado)}}
	},
}

// leerEnv parsea KEY=VALUE de un archivo .env sin exportarlo al proceso.
func leerEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			env[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return env, sc.Err()
}

func main() {
	caso := flag.String("caso", "factura_gravado_simple", "caso a enviar")
	dry := flag.Bool("dry", false, "solo imprime el documentBody, sin enviar")
	fixture := flag.Bool("fixture", false, "si queda ACEPTADO, guarda el body en internal/provider/apisunat/testdata/<caso>.json")
	numero := flag.Int("numero", 0, "correlativo a usar (0 = lastNumber+1)")
	envPath := flag.String("env", "../.env", "archivo .env")
	flag.Parse()

	env, err := leerEnv(*envPath)
	if err != nil {
		log.Fatalf("leer %s: %v", *envPath, err)
	}
	get := func(k string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return env[k]
	}
	build, ok := casos[*caso]
	if !ok {
		var ks []string
		for k := range casos {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		log.Fatalf("caso %q desconocido; casos: %s", *caso, strings.Join(ks, ", "))
	}
	personaID, token := get("APISUNAT_PERSONA_ID"), get("APISUNAT_PERSONA_TOKEN")
	redact := func(s string) string {
		for _, sec := range []string{token, personaID} {
			if sec != "" {
				s = strings.ReplaceAll(s, sec, "***")
			}
		}
		return s
	}
	baseURL := get("APISUNAT_BASE_URL")
	if baseURL == "" {
		baseURL = "https://back.apisunat.com"
	}
	cl := apisunat.New(baseURL, personaID, token, nil)
	ctx := context.Background()
	em := apisunat.Emisor{RUC: get("EMISOR_RUC"), RazonSocial: get("EMISOR_RAZON_SOCIAL"), Direccion: get("EMISOR_DIRECCION"), Ubigeo: get("EMISOR_UBIGEO")}
	tasa := d("0.18")
	if v := get("IGV_TASA"); v != "" {
		tasa = d(v)
	}

	c := build()
	c.FechaEmision = time.Now().In(lima)
	c.Correlativo = *numero
	if *dry && c.Correlativo == 0 {
		c.Correlativo = 1
	}
	if !*dry {
		// El mismo URL sirve DESARROLLO y PRODUCCIÓN (lo decide el token): sin esto se emitiría un CPE real.
		if env := get("APISUNAT_ENV"); env != "DESARROLLO" {
			log.Fatalf("APISUNAT_ENV=%q: el sandbox solo envía con APISUNAT_ENV=DESARROLLO (use -dry para ver el body)", env)
		}
		// Segundo guard: el propio APISUNAT dice si el token es de producción.
		prod, err := cl.Production(ctx, string(c.Tipo), c.Serie)
		if err != nil {
			log.Fatalf("production: %s", redact(err.Error()))
		}
		if prod {
			log.Fatalf("APISUNAT reporta production=true para este token: abortado, el sandbox nunca emite CPE reales")
		}
		last, err := cl.LastNumber(ctx, string(c.Tipo), c.Serie)
		if err != nil {
			log.Fatalf("lastNumber: %s", redact(err.Error()))
		}
		fmt.Printf("lastNumber %s-%s = %d\n", c.Tipo, c.Serie, last)
		if c.Correlativo == 0 {
			c.Correlativo = last + 1
		}
	}
	t, err := c.Validar(tasa)
	if err != nil {
		log.Fatalf("validar: %v", err)
	}
	body, err := apisunat.BuildDocumentBody(c, t, em)
	if err != nil {
		log.Fatalf("documentBody: %v", err)
	}
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, body, "", "  ")
	pretty.WriteByte('\n')
	fileName := domain.FileName(em.RUC, c.Tipo, c.Serie, c.Correlativo)
	fmt.Printf("caso=%s fileName=%s fecha=%s total=%s\n", *caso, fileName, c.FechaEmision.Format("2006-01-02"), t.Total.StringFixed(2))
	if *dry {
		os.Stdout.Write(pretty.Bytes())
		return
	}

	id, err := cl.Send(ctx, fileName, body, "")
	if err != nil {
		log.Fatalf("sendBill: %s", redact(err.Error()))
	}
	fmt.Printf("sendBill → PENDIENTE documentId=%s\n", id)
	if found, err := cl.FindBySerieNumero(ctx, string(c.Tipo), c.Serie, c.Correlativo); err != nil {
		fmt.Printf("getAll inmediato: error %s\n", redact(err.Error()))
	} else if found == nil {
		fmt.Println("getAll inmediato: no encontrado")
	} else {
		fmt.Printf("getAll inmediato: id=%s status=%s\n", found.ID, found.Status)
	}

	var doc provider.Documento
	for i := 0; i < 20; i++ {
		time.Sleep(3 * time.Second)
		if doc, err = cl.Get(ctx, id); err != nil {
			fmt.Printf("getById: %s\n", redact(err.Error()))
			continue
		}
		if doc.Status != provider.Pendiente {
			break
		}
	}
	fmt.Printf("status=%s\nfaults=%s\nnotes=%s\n", doc.Status, redact(strings.Join(doc.Faults, " | ")), redact(strings.Join(doc.Notes, " | ")))
	if *fixture && doc.Status == provider.Aceptado {
		out := filepath.Join("internal", "provider", "apisunat", "testdata", *caso+".json")
		if err := os.WriteFile(out, pretty.Bytes(), 0o644); err != nil {
			log.Fatalf("guardar fixture: %v", err)
		}
		fmt.Println("fixture guardado en", out)
	}
}
