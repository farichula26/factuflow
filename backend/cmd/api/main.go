// Command api arranca FactuFlow: migra, verifica series, levanta relay + consumidores Kafka y la API HTTP.
//
//	cd backend && set -a; source ../.env; set +a; go run ./cmd/api
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"

	"github.com/farid/factuflow/internal/agent"
	"github.com/farid/factuflow/internal/archiver"
	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/handler"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/provider/apisunat"
	"github.com/farid/factuflow/internal/repository"
)

func main() {
	if err := run(); err != nil {
		slog.Error("factuflow terminó con error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pcfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	// Sin workers paralelos de Postgres: Estadísticas ya reparte sus consultas entre conexiones, y los workers piden
	// memoria compartida que agota el /dev/shm de 64 MB de un contenedor por defecto (error SQLSTATE 53100 con 5 usuarios).
	if _, ok := pcfg.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"]; !ok {
		pcfg.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	}
	// Cada partición de cada cola tiene su worker (4 colas × 3 particiones) además de HTTP y el archivador: el
	// default de pgx (máx(4, CPUs)) los haría esperar conexión. Se ajusta con pool_max_conns en DATABASE_URL.
	if !strings.Contains(cfg.DatabaseURL, "pool_max_conns") {
		pcfg.MaxConns = max(pcfg.MaxConns, 20)
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := &repository.Repo{Pool: pool}
	if err := repository.Migrate(ctx, pool); err != nil {
		return err
	}
	// La salud arranca "arriba": una caída que quedó abierta es de un proceso anterior.
	// shortcut: una caída abierta por un proceso que murió se cierra a la hora de arranque (sobreestima); mejorar con heartbeat si importa
	if err := repo.CerrarCaida(ctx, time.Now()); err != nil {
		return err
	}

	producer, err := kafka.NewProducer(cfg.KafkaBrokers)
	if err != nil {
		return err
	}
	defer producer.Close()
	adm := kadm.NewClient(producer)
	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = kafka.EnsureTopics(tctx, adm)
	cancel()
	if err != nil {
		return err
	}

	prov := apisunat.New(cfg.APISUNATBaseURL, cfg.APISUNATPersonaID, cfg.APISUNATPersonaToken, nil)
	if err := handler.VerificarSeries(ctx, repo, prov); err != nil {
		return err
	}
	if err := handler.VerificarAmbiente(ctx, repo, prov.Production, cfg.APISUNATEnv); err != nil {
		return err
	}

	hub := &handler.Hub{}
	salud := &kafka.Salud{}
	archWorker := archiver.New(repo, cfg.EmisorRUC, cfg.ArchiveDir, cfg.APISUNATBaseURL, nil)
	proc := &kafka.Processor{Store: repo, Bajas: repo, Provider: prov, Ladder: kafka.NewLadder(cfg.RetryDelays), Notify: hub.Publish, OnFinal: archWorker.Trigger, Salud: salud}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		archWorker.Run(ctx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		(&kafka.Relay{Repo: repo, Client: producer}).Run(ctx)
	}()
	for _, c := range kafka.Consumidores(cfg.KafkaBrokers, proc, producer) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Run(ctx); err != nil {
				slog.Error("consumidor kafka detenido", "group", c.Group, "err", err)
				stop() // sin un consumidor los CPE quedarían encolados sin aviso
			}
		}()
	}

	em := apisunat.Emisor{RUC: cfg.EmisorRUC, RazonSocial: cfg.EmisorRazonSocial, Direccion: cfg.EmisorDireccion, Ubigeo: cfg.EmisorUbigeo}
	h := handler.New(cfg, repo, prov, hub, adm)
	h.Salud = salud
	h.BuildBody = func(c domain.Comprobante, t domain.Totales) ([]byte, error) {
		return apisunat.BuildDocumentBody(c, t, em)
	}
	if cfg.GeminiAPIKey != "" {
		ag, err := agent.New(ctx, cfg, repo, h.Validator)
		if err != nil {
			slog.Warn("no se pudo inicializar el copiloto IA; /api/agent/chat quedará deshabilitado", "err", err)
		} else {
			h.Agent = ag
		}
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 10 * time.Second, // sin WriteTimeout: cortaría el stream SSE
	}
	srv.RegisterOnShutdown(hub.Close)
	errc := make(chan error, 1)
	go func() {
		slog.Info("api escuchando", "addr", cfg.HTTPAddr, "ambiente", cfg.APISUNATEnv)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err = <-errc:
		stop()
	case <-ctx.Done():
	}
	slog.Info("apagando")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if serr := srv.Shutdown(sctx); serr != nil {
		slog.Error("shutdown http", "err", serr)
	}
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
