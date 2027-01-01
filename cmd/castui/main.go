// Command castui is a small sender for Cast receivers and Rokus: it discovers
// devices on the LAN, serves a local media file over HTTP and drives playback
// from a Bubble Tea interface.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/dlna"
	"github.com/leonisauro/castui/internal/media"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/remote/androidtvadapter"
	"github.com/leonisauro/castui/internal/remote/androidtvremote"
	"github.com/leonisauro/castui/internal/remote/credential"
	"github.com/leonisauro/castui/internal/remote/lgadapter"
	"github.com/leonisauro/castui/internal/remote/rokuadapter"
	"github.com/leonisauro/castui/internal/roku"
	"github.com/leonisauro/castui/internal/streaming"
	"github.com/leonisauro/castui/internal/termimage"
	"github.com/leonisauro/castui/internal/tui"
)

var (
	version = "devel"
	commit  = "unknown"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "castui:", err)
		os.Exit(1)
	}
}

func run() error {
	debug := flag.Bool("debug", false, "escribe un log de depuración en ~/.cache/castui/castui.log")
	target := flag.String("d", "", "dispositivo: nombre, IP o host:puerto")
	startDir := flag.String("dir", "", "carpeta inicial del navegador de archivos")
	listDevices := flag.Bool("list-devices", false, "lista los dispositivos y sale (no castea)")
	listLG := flag.Bool("list-lg", false, "busca solo endpoints LG webOS SSAP y sale")
	listLGStream := flag.Bool("list-lg-stream", false, "busca solo MediaRenderer/DLNA en la IPv4 LG indicada y sale")
	lgRemote := flag.Bool("lg-remote", false, "busca LG webOS SSAP y abre Remote Control si hay un solo candidato")
	lgStream := flag.Bool("lg-stream", false, "abre Cast usando solo DLNA en la IPv4 LG indicada")
	lgIPv4 := flag.String("lg-ipv4", "", "IPv4 de destino para --lg-stream, --list-lg-stream o --lg-remote")
	showVersion := flag.Bool("version", false, "muestra la versión y sale")
	initConfig := flag.Bool("init-config", false, "crea o migra la configuración y sale")
	terminalInfo := flag.Bool("terminal-info", false, "muestra el modo gráfico seleccionado sin consultar el terminal")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "uso: castui [-d dispositivo] [--dir carpeta] [--debug] [--list-devices] [archivo]\n")
		fmt.Fprintf(out, "     castui --list-lg\n")
		fmt.Fprintf(out, "     castui --list-lg-stream --lg-ipv4 <ipv4>\n")
		fmt.Fprintf(out, "     castui --lg-remote [--lg-ipv4 <ipv4>]\n")
		fmt.Fprintf(out, "     castui --lg-stream --lg-ipv4 <ipv4> [archivo]\n")
		fmt.Fprintf(out, "     castui [--version | --init-config | --terminal-info]\n\n")
		fmt.Fprintf(out, "  -d              nombre, IP o host:puerto; si falta, se elige en la TUI\n")
		fmt.Fprintf(out, "  --dir           carpeta inicial de Files; por omisión se usa el directorio actual\n")
		fmt.Fprintf(out, "  --debug         log de frames Cast/ECP y peticiones HTTP en ~/.cache/castui/castui.log\n")
		fmt.Fprintf(out, "  --list-devices  imprime los dispositivos descubiertos y sale\n")
		fmt.Fprintf(out, "  --list-lg       busca solo dispositivos que anuncien webOS SSAP\n")
		fmt.Fprintf(out, "  --list-lg-stream busca solo MediaRenderer/DLNA en la IPv4 seleccionada\n")
		fmt.Fprintf(out, "  --lg-remote     busca solo SSAP LG; abre Remote Control si el objetivo es inequívoco\n")
		fmt.Fprintf(out, "  --lg-stream     abre Files/Cast mediante DLNA únicamente; no intenta Google Cast\n")
		fmt.Fprintf(out, "  --lg-ipv4       limita la operación LG a la IPv4 indicada\n")
		fmt.Fprintf(out, "  --version       muestra versión y commit; no descubre dispositivos\n")
		fmt.Fprintf(out, "  --init-config   crea o migra configuración sin descubrir dispositivos\n")
		fmt.Fprintf(out, "  --terminal-info muestra la preferencia y selección por TTY/entorno, sin consultas activas\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	commandCount := 0
	for _, selected := range []bool{*showVersion, *initConfig, *terminalInfo} {
		if selected {
			commandCount++
		}
	}
	if commandCount > 1 {
		return fmt.Errorf("elige solo uno de --version, --init-config o --terminal-info")
	}
	if commandCount == 1 {
		if *debug || *target != "" || *startDir != "" || *listDevices || *listLG || *listLGStream || *lgRemote || *lgStream || *lgIPv4 != "" || flag.NArg() != 0 {
			return fmt.Errorf("--version, --init-config y --terminal-info no se combinan con acciones de dispositivo")
		}
		switch {
		case *showVersion:
			fmt.Fprintln(os.Stdout, versionInfo())
		case *initConfig:
			if err := initializeConfig(); err != nil {
				return err
			}
			fmt.Fprintf(os.Stdout, "configuración lista: %s\n", config.Path())
		case *terminalInfo:
			state, loadErr := config.Load()
			caps := termimage.Detect()
			fmt.Fprintln(os.Stdout, terminalInfoLine(caps, state, loadErr))
		}
		return nil
	}
	if *lgStream && *listLGStream {
		return fmt.Errorf("elige --lg-stream o --list-lg-stream")
	}
	if *listLG && (*debug || *target != "" || *startDir != "" || *listDevices || *listLGStream || *lgRemote || *lgStream || *lgIPv4 != "" || flag.NArg() != 0) {
		return fmt.Errorf("--list-lg se usa por separado")
	}
	if *lgRemote && (*lgStream || *listLGStream) {
		return fmt.Errorf("elige una sola operación LG")
	}
	if *lgIPv4 != "" && !(*lgRemote || *lgStream || *listLGStream) {
		return fmt.Errorf("--lg-ipv4 requiere una operación LG")
	}
	if *lgIPv4 != "" {
		ip := net.ParseIP(strings.TrimSpace(*lgIPv4))
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("--lg-ipv4 requiere una dirección IPv4")
		}
		*lgIPv4 = ip.To4().String()
	}
	if *lgStream || *listLGStream {
		if *lgIPv4 == "" {
			return fmt.Errorf("--lg-stream y --list-lg-stream requieren --lg-ipv4")
		}
		if *debug || *target != "" || *listDevices || *listLG || *listLGStream && *startDir != "" || flag.NArg() != 0 && *listLGStream {
			return fmt.Errorf("la operación de streaming LG se usa por separado")
		}
	}
	if *lgRemote {
		if *debug || *target != "" || *startDir != "" || *listDevices || *listLG || *listLGStream || *lgStream || flag.NArg() != 0 {
			return fmt.Errorf("--lg-remote se usa por separado")
		}
	}
	if flag.NArg() > 1 {
		return fmt.Errorf("solo se acepta un archivo (recibidos %d argumentos)", flag.NArg())
	}
	file := ""
	if flag.NArg() == 1 {
		file = flag.Arg(0)
	}
	if *startDir != "" {
		info, err := os.Stat(*startDir)
		if err != nil {
			return fmt.Errorf("carpeta inicial: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("carpeta inicial %q no es un directorio", *startDir)
		}
		absolute, err := filepath.Abs(*startDir)
		if err != nil {
			return fmt.Errorf("resolver carpeta inicial: %w", err)
		}
		*startDir = absolute
		if *listDevices {
			return fmt.Errorf("--dir solo se usa con el navegador interactivo, no con --list-devices")
		}
		if !isTerminal(os.Stdout) {
			return fmt.Errorf("--dir requiere la TUI interactiva")
		}
	}
	debugOn := *debug || os.Getenv("CASTUI_DEBUG") == "1"

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *listLG {
		return listLGDevices(ctx)
	}
	if *listLGStream {
		return listLGStreaming(ctx, *lgIPv4)
	}

	logger, closeLog, err := openDebugLog(debugOn)
	if err != nil {
		return fmt.Errorf("abrir log de depuración: %w", err)
	}
	defer closeLog()
	debugf := func(format string, args ...any) {
		if logger != nil {
			logger.Printf(format, args...)
		}
	}
	if logger != nil {
		cast.SetDebug(logger.Printf)
		roku.SetDebug(logger.Printf)
		logger.Print("=== castui start ===")
	}

	if *listDevices {
		devices, err := device.Discover(ctx)
		if err != nil {
			return fmt.Errorf("descubrir dispositivos: %w", err)
		}
		debugf("DISCOVER found %d devices", len(devices))
		for _, d := range devices {
			debugf("DISCOVER device kind=%s name=%q host=%s model=%q id=%q hint=%q", d.Kind, d.Name, d.Addr(), d.Model, d.ID, d.Hint)
			line := fmt.Sprintf("[%s] %s", d.Kind, d.String())
			if d.Hint != "" {
				line += "  ↳ " + d.Hint
			}
			fmt.Println(line)
		}
		if len(devices) == 0 {
			fmt.Fprintln(os.Stderr, "castui: no se encontraron dispositivos multimedia")
		}
		return nil
	}

	if file != "" {
		fi, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("archivo: %w", err)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("archivo %q no es un fichero regular", file)
		}
		if fi.Size() == 0 {
			return fmt.Errorf("archivo %q está vacío", file)
		}
	}

	var devices []device.Device
	var selected *device.Device
	interactive := isTerminal(os.Stdout)
	if *lgRemote {
		physicalDevices, discoverErr := (device.LGSSAPDiscovery{Host: *lgIPv4}).Discover(ctx)
		if discoverErr != nil {
			return fmt.Errorf("descubrir LG SSAP: %w", discoverErr)
		}
		if len(physicalDevices) == 0 {
			if *lgIPv4 != "" {
				return fmt.Errorf("no se encontró un endpoint LG webOS SSAP en %s", *lgIPv4)
			}
			return fmt.Errorf("no se encontraron dispositivos que anuncien webOS SSAP")
		}
		if len(physicalDevices) > 1 {
			for _, candidate := range physicalDevices {
				if remote, ok := candidate.RemoteEndpointFor(device.LGSSAPProtocol); ok {
					fmt.Printf("[lg-ssap] %s  %s:%d\n", candidate.PreferredName(), remote.Endpoint.Host, remote.Endpoint.Port)
				}
			}
			if *lgIPv4 == "" {
				return fmt.Errorf("se encontraron varios objetivos LG; confirme cuál desea en --lg-ipv4")
			}
			return fmt.Errorf("se encontraron varias identidades LG SSAP en %s; no se seleccionó ninguna", *lgIPv4)
		}
		physical := physicalDevices[0]
		endpoint, ok := physical.RemoteEndpointFor(device.LGSSAPProtocol)
		if !ok {
			return fmt.Errorf("LG SSAP no anunció un endpoint remoto válido")
		}
		selected = &device.Device{
			Kind:           device.KindForProtocol(device.LGSSAPProtocol),
			Name:           physical.DisplayName,
			Host:           endpoint.Endpoint.Host,
			Port:           endpoint.Endpoint.Port,
			ID:             physical.ID,
			Source:         device.LGSSAPDiscoveryName,
			PhysicalDevice: &physical,
		}
	} else if *lgStream {
		dev, discoverErr := resolveLGStreamingTarget(ctx, *lgIPv4)
		if discoverErr != nil {
			return discoverErr
		}
		selected = &dev
	} else if *target != "" {
		dev, err := device.Resolve(ctx, *target)
		if err != nil {
			// A failed resolution is best reported with what was actually found.
			found, _ := device.Discover(ctx)
			return fmt.Errorf("no se pudo resolver %q: %w%s", *target, err, deviceListSuffix(found))
		}
		debugf("RESOLVE target=%q -> [%s] %s", *target, dev.Kind, dev.String())
		selected = &dev
	} else {
		devices, err = initialDeviceDiscovery(ctx, interactive, device.Discover)
		if err != nil {
			return fmt.Errorf("descubrir dispositivos: %w", err)
		}
		if interactive {
			debugf("DISCOVER deferred to asynchronous TUI scan")
		} else {
			debugf("DISCOVER found %d devices", len(devices))
			for _, d := range devices {
				debugf("DISCOVER device kind=%s name=%q host=%s model=%q id=%q hint=%q", d.Kind, d.Name, d.Addr(), d.Model, d.ID, d.Hint)
			}
		}
	}
	var initialState *config.State
	dlnaFinishPolicy := &atomic.Bool{}
	if saved, loadErr := config.Load(); loadErr == nil {
		initialState = &saved
		dlnaFinishPolicy.Store(saved.DLNANearEndStopAsFinish)
	}
	streamingSvc, err := newStreamingService(dlnaFinishPolicy)
	if err != nil {
		return fmt.Errorf("configurar transportes multimedia: %w", err)
	}

	connect := func(ctx context.Context, dev device.Device) (tui.Target, error) {
		sess, endpoint, err := openStreamingSession(ctx, streamingSvc, dev)
		if err != nil {
			return tui.Target{}, err
		}
		ms, err := media.NewForPeer(endpoint.Addr())
		if err != nil {
			if cerr := sess.Close(); cerr != nil && logger != nil {
				logger.Printf("CONNECT session close after media failure: %v", cerr)
			}
			return tui.Target{}, err
		}
		ms.SetDLNAContentFeatures(sess.Capabilities().DLNAContentFeatures)
		if logger != nil {
			ms.SetDebug(logger.Printf)
		}
		return tui.Target{Session: sess, Media: ms, ServerURL: ms.URL()}, nil
	}
	scan := func(ctx context.Context) ([]device.Device, error) { return device.Discover(ctx) }
	progressScanStatus := func(ctx context.Context, publish func([]device.Device)) (bool, error) {
		return device.DiscoverProgressWithCompleteness(ctx, publish)
	}

	if !interactive {
		if *lgRemote {
			return fmt.Errorf("--lg-remote requiere una terminal interactiva")
		}
		if *lgStream && file == "" {
			return fmt.Errorf("--lg-stream sin archivo requiere una terminal interactiva")
		}
		return runHeadless(ctx, selected, devices, file, logger, streamingSvc)
	}

	// Universal device service: registers physical devices discovered so
	// far and opens autonomous remote sessions, keyed by endpoint protocol
	// (Roku ECP, Android TV ADB, LG webOS SSAP; future adapters register
	// their protocol here without touching the service or the TUI). It is
	// independent from the per-tab streaming sessions below.
	rokuConn := rokuadapter.NewConnector()
	svc := devicesvc.New(map[string]devicesvc.RemoteConnector{
		rokuadapter.ProtocolName: func(ctx context.Context, deviceID string, ep device.Endpoint) (remote.Session, error) {
			return rokuConn.Connect(ctx, deviceID, ep.Host, ep.Port)
		},
	})
	svc.SetDebugf(debugf)
	// Credential infrastructure: protocol-independent secure storage only.
	// There is deliberately no in-memory or plaintext fallback: when the
	// platform backend is unavailable, pairing-capable transports report
	// ErrAuthRequired with an explicit "almacén no disponible" explanation
	// and the cleanup hook is not registered. A future platform backend
	// only needs to implement credential.Backend and be returned by
	// credential.PlatformBackend; connectors stay unchanged.
	var creds remote.CredentialProvider
	if backend, berr := credential.PlatformBackend(); berr != nil {
		debugf("REMOTE almacén de credenciales seguro no disponible: %v", berr)
	} else if p, perr := credential.NewPersistent(backend); perr != nil {
		debugf("REMOTE almacén de credenciales seguro no disponible: %v", perr)
	} else {
		creds = p
	}
	if err := svc.RegisterConnector(androidtvadapter.ProtocolName,
		androidtvadapter.NewConnector(androidtvadapter.Options{})); err != nil {
		debugf("REMOTE register androidtv-adb connector failed: %v", err)
	}
	if err := svc.RegisterConnector(androidtvremote.ProtocolName,
		androidtvremote.NewConnector(androidtvremote.Options{Credentials: creds})); err != nil {
		debugf("REMOTE register androidtv-remote-v2 connector failed: %v", err)
	}
	if err := svc.RegisterConnector(lgadapter.ProtocolName,
		lgadapter.NewConnector(lgadapter.Options{Credentials: creds})); err != nil {
		debugf("REMOTE register lg-ssap connector failed: %v", err)
	}
	svc.SetCredentialCleanup(credential.CleanupHook(creds))
	svc.SetCredentialCleanupJournal(devicesvc.NewFileCredentialCleanupJournal(filepath.Join(config.Dir(), "credential-cleanup")))
	if err := svc.RecoverCredentialCleanup(); err != nil {
		if err == devicesvc.ErrCredentialCleanupPending {
			fmt.Fprintln(os.Stderr, "castui: credential cleanup remains pending; the affected device stays blocked")
		} else {
			fmt.Fprintln(os.Stderr, "castui: credential cleanup journal is unavailable; remote device registration is blocked")
		}
		debugf("REMOTE credential cleanup recovery incomplete: %v", err)
	}
	// Initial registrations are discovery observations (same contract as
	// later scans): provenance + freshness stamped, useful from t=0 for
	// endpoint lifecycle. The source names mirror device.discoverySources.
	at := time.Now()
	for _, d := range devices {
		registerObservationObj(svc, d, at, debugf)
	}
	if selected != nil {
		registerObservationObj(svc, *selected, at, debugf)
	}
	defer func() {
		if err := svc.CloseAll(); err != nil {
			debugf("REMOTE close all failed: %v", err)
		}
	}()

	opts := tui.Options{
		State:                      initialState,
		Devices:                    devices,
		Device:                     selected,
		FilePath:                   file,
		StartDir:                   *startDir,
		Connect:                    connect,
		Scan:                       scan,
		ProgressScanStatus:         progressScanStatus,
		Debugf:                     debugf,
		DevicesSvc:                 svc,
		SetDLNANearEndStopAsFinish: func(enabled bool) { dlnaFinishPolicy.Store(enabled) },
		StartRemote:                *lgRemote,
		DeferConnect:               *lgStream && file == "",
	}
	m := tui.New(ctx, opts)
	defer func() {
		if cleanup := m.GraphicsCleanup(); cleanup != "" {
			_, _ = os.Stdout.Write([]byte(cleanup))
		}
		m.Shutdown()
	}()

	p := tea.NewProgram(m)
	done := make(chan struct{})
	defer close(done)
	go func() {
		// SIGTERM (or SIGINT before the TUI owns the terminal) must not leave
		// the program running: ask Bubble Tea to quit; the deferred Shutdown
		// performs the teardown.
		select {
		case <-ctx.Done():
			p.Send(tea.Quit())
		case <-done:
		}
	}()
	if _, err := p.Run(); err != nil {
		return err
	}
	return nil
}

func initialDeviceDiscovery(ctx context.Context, interactive bool, discover func(context.Context) ([]device.Device, error)) ([]device.Device, error) {
	if interactive {
		return nil, nil
	}
	return discover(ctx)
}

func terminalInfoLine(caps termimage.Caps, state config.State, loadErr error) string {
	preference := "auto"
	preferenceStatus := "loaded"
	if loadErr == nil {
		preference = config.NormalizeImageBackend(state.Appearance.ImageBackend)
	} else {
		preferenceStatus = "unavailable"
	}
	selected := termimage.Resolve(preference, caps)
	return fmt.Sprintf("image_backend=%s preference=%s preference_status=%s interactive=%t true_color=%t source=%s",
		selected, preference, preferenceStatus, caps.Interactive, caps.TrueColor, caps.Source)
}

// newStreamingService is the composition root for protocol-specific playback
// connectors. The service dispatches from discovered streaming capabilities,
// never from a legacy Kind default.
func newStreamingService(policies ...*atomic.Bool) (*streaming.Service, error) {
	var dlnaPolicy *atomic.Bool
	if len(policies) > 0 {
		dlnaPolicy = policies[0]
	}
	service := streaming.New()
	registrations := []struct {
		protocol  string
		connector streaming.Connector
	}{
		{"cast", func(ctx context.Context, target streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			return cast.NewSession(ctx, cast.Device{Name: target.Name, Host: endpoint.Host, Port: endpoint.Port})
		}},
		{"roku-ecp", func(ctx context.Context, _ streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			return roku.NewSessionClient(ctx, roku.NewClient(endpoint.Host, endpoint.Port))
		}},
		{dlna.Protocol, func(ctx context.Context, _ streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			return dlna.NewSession(ctx, dlna.SessionConfig{
				AVTransportServiceType:       endpoint.Metadata[dlna.MetadataAVTransportServiceType],
				AVTransportControlURL:        endpoint.Metadata[dlna.MetadataAVTransportControlURL],
				ConnectionManagerServiceType: endpoint.Metadata[dlna.MetadataConnectionManagerServiceType],
				ConnectionManagerControlURL:  endpoint.Metadata[dlna.MetadataConnectionManagerControlURL],
				AssumeNearEndStopIsFinish:    dlnaPolicy != nil && dlnaPolicy.Load(),
			})
		}},
	}
	for _, registration := range registrations {
		if err := service.Register(registration.protocol, registration.connector); err != nil {
			return nil, err
		}
	}
	return service, nil
}

func streamingTarget(dev device.Device) streaming.Target {
	physical := dev.Physical()
	target := streaming.Target{ID: physical.ID, Name: physical.PreferredName()}
	for _, capability := range physical.StreamingEndpoints() {
		target.Endpoints = append(target.Endpoints, streaming.Endpoint{
			Protocol: capability.Protocol,
			Host:     capability.Endpoint.Host,
			Port:     capability.Endpoint.Port,
			Metadata: capability.Metadata,
		})
	}
	return target
}

func openStreamingSession(ctx context.Context, service *streaming.Service, dev device.Device) (streaming.Session, streaming.Endpoint, error) {
	if service == nil {
		return nil, streaming.Endpoint{}, fmt.Errorf("streaming service is nil")
	}
	return service.Open(ctx, streamingTarget(dev))
}

// newStreamingSession is retained for call-site compatibility and focused
// tests; normal application paths reuse the registered service instance.
func newStreamingSession(ctx context.Context, dev device.Device) (tui.Session, error) {
	service, err := newStreamingService()
	if err != nil {
		return nil, err
	}
	session, _, err := openStreamingSession(ctx, service, dev)
	return session, err
}

// runHeadless is the non-TTY behaviour: with -d it can cast and wait; without
// a target it just lists what discovery found (there is no picker).
func runHeadless(ctx context.Context, selected *device.Device, devices []device.Device, file string, logger *log.Logger, streamingSvc *streaming.Service) error {
	if selected == nil {
		if len(devices) == 0 {
			return fmt.Errorf("no se encontraron dispositivos multimedia")
		}
		fmt.Println("dispositivos encontrados:")
		for _, d := range devices {
			fmt.Printf("  [%s] %s\n", d.Kind, d.String())
		}
		fmt.Println("elige uno con -d <nombre|ip>")
		return nil
	}
	dev := *selected

	sess, endpoint, err := openStreamingSession(ctx, streamingSvc, dev)
	if err != nil {
		return fmt.Errorf("conectar a %s: %w", dev.String(), err)
	}
	defer func() {
		if err := sess.Close(); err != nil && logger != nil {
			logger.Printf("headless session close: %v", err)
		}
	}()
	fmt.Printf("dispositivo: [%s] %s\n", dev.Kind, dev.String())

	// Remember the device for the next run (the TUI does the same on connect).
	// Load migrates v1 in memory; a corrupt file returns ErrCorrupt and is
	// preserved (never overwritten with defaults): surface it instead.
	if st, err := config.Load(); err == nil {
		st.LastDevice, st.LastHost, st.LastDeviceID = dev.Name, dev.Host, dev.Physical().ID
		st.UpsertDevice(config.RegisteredDevice{
			ID:          dev.Physical().ID,
			DisplayName: dev.Name,
			Model:       dev.Model,
			Endpoints:   []config.DeviceEndpoint{{Protocol: headlessProtocol(dev), Host: dev.Host, Port: devPortOf(dev)}},
		}) // Manufacturer intentionally left empty: legacy Device carries none; never invented.
		if serr := config.Save(st); serr != nil && logger != nil {
			// Never silently discard a headless save failure.
			logger.Printf("CONFIG save failed: %v", serr)
		}
	} else if logger != nil {
		logger.Printf("CONFIG load failed (file preserved): %v", err)
	}

	if file != "" {
		ms, err := media.NewForPeer(endpoint.Addr())
		if err != nil {
			return err
		}
		defer func() {
			if cerr := ms.Close(); cerr != nil && logger != nil {
				logger.Printf("headless media close: %v", cerr)
			}
		}()
		ms.SetDLNAContentFeatures(sess.Capabilities().DLNAContentFeatures)
		if logger != nil {
			ms.SetDebug(logger.Printf)
		}
		url, mime, err := ms.SetFile(file)
		if err != nil {
			return err
		}
		fi, _ := os.Stat(file)
		mediaItem := streaming.Media{URL: url, MIME: mime, Title: filepath.Base(file), Local: true}
		if fi != nil {
			mediaItem.Size = fi.Size()
		}
		if err := sess.Load(ctx, mediaItem); err != nil {
			return err
		}
		fmt.Printf("reproducción solicitada: %s en %s\nservidor: %s\nesperando Ctrl+C para parar…\n", file, dev.Name, ms.URL())
		<-ctx.Done()
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if serr := sess.Stop(stopCtx); serr != nil && logger != nil {
			logger.Printf("headless stop: %v", serr)
		}
		return nil
	}

	st, err := sess.Status(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("estado: %s idleReason=%q posición=%s duración=%s\n",
		st.PlayerState, st.IdleReason, st.Position.Round(time.Second), st.Duration.Round(time.Second))
	return nil
}

// isTerminal reports whether f is a character device (a TTY), without pulling
// in a terminal package.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func listLGDevices(ctx context.Context) error {
	devices, err := (device.LGSSAPDiscovery{}).Discover(ctx)
	if err != nil {
		return fmt.Errorf("descubrir LG webOS SSAP: %w", err)
	}
	if len(devices) == 0 {
		fmt.Println("no se encontraron dispositivos que anuncien webOS SSAP")
		return nil
	}
	for _, physical := range devices {
		endpoint, ok := physical.RemoteEndpointFor(device.LGSSAPProtocol)
		if !ok {
			continue
		}
		fmt.Printf("[lg-ssap] %s  %s:%d", physical.PreferredName(), endpoint.Endpoint.Host, endpoint.Endpoint.Port)
		if physical.Model != "" {
			fmt.Printf("  model=%s", physical.Model)
		}
		if physical.HasCapability(device.CapStreaming, dlna.Protocol) {
			fmt.Print("  streaming=DLNA")
		}
		fmt.Println()
	}
	return nil
}

func resolveLGStreamingTarget(ctx context.Context, host string) (device.Device, error) {
	return resolveLGStreamingTargetWith(ctx, host, (device.LGDLNADiscovery{Host: host}).Discover)
}

func resolveLGStreamingTargetWith(ctx context.Context, host string, discover func(context.Context) ([]device.PhysicalDevice, error)) (device.Device, error) {
	renderers, err := discover(ctx)
	if err != nil {
		return device.Device{}, fmt.Errorf("descubrir MediaRenderer DLNA en %s: %w", host, err)
	}
	switch len(renderers) {
	case 0:
		return device.Device{}, fmt.Errorf("no se encontró un MediaRenderer DLNA compatible en %s", host)
	case 1:
		physical := renderers[0]
		endpoint, ok := physical.StreamingEndpoint()
		if !ok || endpoint.Protocol != dlna.Protocol {
			return device.Device{}, fmt.Errorf("el MediaRenderer LG no expone AVTransport utilizable")
		}
		physicalCopy := physical.Clone()
		return device.Device{
			Kind:           device.KindDLNA,
			Name:           physical.DisplayName,
			Host:           endpoint.Endpoint.Host,
			Port:           endpoint.Endpoint.Port,
			Model:          physical.Model,
			ID:             physical.ID,
			Source:         device.LGDLNADiscoveryName,
			PhysicalDevice: &physicalCopy,
		}, nil
	default:
		names := make([]string, len(renderers))
		for i, renderer := range renderers {
			names[i] = renderer.PreferredName()
		}
		return device.Device{}, fmt.Errorf("varios MediaRenderer en %s: %s", host, strings.Join(names, ", "))
	}
}

func listLGStreaming(ctx context.Context, host string) error {
	dev, err := resolveLGStreamingTarget(ctx, host)
	if err != nil {
		return err
	}
	fmt.Printf("[%s] %s", dev.ProtocolLabel(), dev.String())
	if dev.Model != "" {
		fmt.Printf("  model=%s", dev.Model)
	}
	fmt.Println()
	return nil
}

func versionInfo() string {
	return fmt.Sprintf("CastUI %s (commit %s)", version, commit)
}

func initializeConfig() error {
	state, err := config.Load()
	if err != nil {
		return fmt.Errorf("leer configuración: %w", err)
	}
	if err := config.Save(state); err != nil {
		return fmt.Errorf("guardar configuración: %w", err)
	}
	return nil
}

func openDebugLog(on bool) (*log.Logger, func(), error) {
	if !on {
		return nil, func() {}, nil
	}
	path := os.Getenv("CASTUI_LOG")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil, err
		}
		path = filepath.Join(home, ".cache", "castui", "castui.log")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, err
	}
	// Existing logs may have been created by older releases with mode 0644.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	lg := log.New(f, "", log.LstdFlags|log.Lmicroseconds)
	return lg, func() { _ = f.Close() }, nil
}

// headlessProtocol/headless port for the persisted endpoint hint mirror
// the Physical() capability the device actually exposes.
func headlessProtocol(dev device.Device) string {
	// Same canonical rule as Device.ProtocolLabel: the primary
	// capability's protocol, never a Kind-based guess.
	return dev.ProtocolLabel()
}

func devPortOf(dev device.Device) int {
	if dev.Port != 0 {
		return dev.Port
	}
	if c, ok := dev.Physical().PrimaryEndpoint(); ok && c.Endpoint.Port != 0 {
		return c.Endpoint.Port
	}
	if dev.IsRoku() {
		return device.RokuPort
	}
	return device.CastPort
}

// registerObservationObj is the single initial-registration path shared
// by the discovered list and the -d target (provenance + freshness).
func registerObservationObj(svc *devicesvc.Service, d device.Device, at time.Time, debugf func(string, ...any)) {
	source := d.Source
	if source == "" {
		source = "cast-mdns"
		switch d.ProtocolLabel() {
		case "roku-ecp":
			source = "roku-ssdp+sweep"
		case dlna.Protocol:
			source = "dlna-ssdp"
		case "androidtv-adb":
			source = device.AndroidTVDiscoveryName
		}
	}
	if _, err := svc.RegisterObservation(device.Observation{
		Source: source, Device: d.Physical(), ObservedAt: at,
	}); err != nil {
		debugf("REGISTER device=%s failed: %v", d.String(), err)
	}
}

func deviceListSuffix(devices []device.Device) string {
	if len(devices) == 0 {
		return " (no se encontraron dispositivos multimedia)"
	}
	var b strings.Builder
	b.WriteString("\ndispositivos encontrados:")
	for _, d := range devices {
		b.WriteString(fmt.Sprintf("\n  [%s] %s", d.Kind, d.String()))
		if d.Hint != "" {
			b.WriteString("  ↳ " + d.Hint)
		}
	}
	return b.String()
}
