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
	"github.com/farid/factuflow/internal/provider/apisunat/casos"
	"github.com/shopspring/decimal"
)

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

var lima = time.FixedZone("PET", -5*3600)

func main() {
	caso := flag.String("caso", "factura_gravado_simple", "caso a enviar")
	dry := flag.Bool("dry", false, "solo imprime el documentBody, sin enviar")
	fixture := flag.Bool("fixture", false, "si queda ACEPTADO, guarda el body en internal/provider/apisunat/testdata/<caso>.json")
	numero := flag.Int("numero", 0, "correlativo a usar (0 = lastNumber+1)")
	envPath := flag.String("env", "../.env", "archivo .env")
	anular := flag.Bool("anular", false, "si queda ACEPTADO, pide la baja con voidBill y espera su estado final")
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
	build, ok := casos.Casos[*caso]
	if !ok {
		var ks []string
		for k := range casos.Casos {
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
	tasa := decimal.RequireFromString("0.18")
	if v := get("IGV_TASA"); v != "" {
		tasa = decimal.RequireFromString(v)
	}

	c := build(time.Now().In(lima))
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
	if *anular && doc.Status == provider.Aceptado {
		vid, err := cl.Void(ctx, id, "ERROR EN EMISION DE PRUEBA")
		if err != nil {
			log.Fatalf("voidBill: %s", redact(err.Error()))
		}
		fmt.Printf("voidBill → documentId=%s\n", vid)
		var vd provider.Documento
		for i := 0; i < 40; i++ {
			time.Sleep(3 * time.Second)
			if vd, err = cl.Get(ctx, vid); err != nil {
				fmt.Printf("getById baja: %s\n", redact(err.Error()))
				continue
			}
			if vd.Status != provider.Pendiente {
				break
			}
		}
		fmt.Printf("baja status=%s fileName=%s xml=%t cdr=%t\nfaults=%s\nnotes=%s\n", vd.Status, vd.FileName, vd.XMLURL != "", vd.CDRURL != "",
			redact(strings.Join(vd.Faults, " | ")), redact(strings.Join(vd.Notes, " | ")))
		if od, err := cl.Get(ctx, id); err == nil {
			fmt.Printf("original tras baja: status=%s\n", od.Status)
		}
	}
	if *fixture && doc.Status == provider.Aceptado {
		out := filepath.Join("internal", "provider", "apisunat", "testdata", *caso+".json")
		if err := os.WriteFile(out, pretty.Bytes(), 0o644); err != nil {
			log.Fatalf("guardar fixture: %v", err)
		}
		fmt.Println("fixture guardado en", out)
	}
}
