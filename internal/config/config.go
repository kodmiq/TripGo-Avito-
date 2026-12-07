package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config — параметры процесса. Имена переменных зафиксированы курсом.
type Config struct {
	HTTPAddr              string
	LogLevel              slog.Level
	ShutdownTimeout       time.Duration
	HTTPReadTimeout       time.Duration
	HTTPReadHeaderTimeout time.Duration
	HTTPWriteTimeout      time.Duration
	HTTPIdleTimeout       time.Duration

	DatabaseURL             string
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	DatabaseMaxConnLifetime time.Duration
	DatabaseConnectTimeout  time.Duration
	DatabaseQueryTimeout    time.Duration
	IdempotencyTTL          time.Duration

	OTELServiceName        string
	OTELEndpoint           string
	OTELProtocol           string
	OTELResourceAttributes string
	OTELTracesSampler      string

	PositionCheckInterval time.Duration
	PositionStaleAfter    time.Duration
	PositionWorkers       int
	PositionQueueSize     int
	PositionScanBatchSize int
	PushGRPCAddr          string
	PushRequestTimeout    time.Duration

	GRPCAddr             string
	BrokerBrokers        string
	BrokerTimeout        time.Duration
	TripEventsTopic      string
	TripCommandsTopic    string
	TripCommandsDLQTopic string
	ConsumerGroup        string
}

// LoadDotEnv читает .env.example, затем перекрывает его файлом .env от tripgoctl.
func LoadDotEnv() error {
	if _, err := os.Stat(".env.example"); err == nil {
		if err := godotenv.Load(".env.example"); err != nil {
			return err
		}
	}
	if _, err := os.Stat(".env"); err == nil {
		if err := godotenv.Overload(".env"); err != nil {
			return err
		}
	}
	return nil
}

// Parse читает конфигурацию из окружения. Пустая обязательная переменная
// и нулевой таймаут — ошибка старта, а не молчаливое значение по умолчанию.
func Parse() (Config, error) {
	var cfg Config
	if err := parseServer(&cfg); err != nil {
		return Config{}, err
	}
	if err := parseDatabase(&cfg); err != nil {
		return Config{}, err
	}
	if err := parseTelemetry(&cfg); err != nil {
		return Config{}, err
	}
	if err := parsePositions(&cfg); err != nil {
		return Config{}, err
	}
	if err := parseBroker(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseServer(cfg *Config) error {
	var err error
	if cfg.HTTPAddr, err = required("HTTP_ADDR"); err != nil {
		return err
	}
	if cfg.LogLevel, err = logLevel("LOG_LEVEL"); err != nil {
		return err
	}
	if cfg.ShutdownTimeout, err = duration("SHUTDOWN_TIMEOUT"); err != nil {
		return err
	}
	if cfg.HTTPReadTimeout, err = duration("HTTP_READ_TIMEOUT"); err != nil {
		return err
	}
	if cfg.HTTPReadHeaderTimeout, err = duration("HTTP_READ_HEADER_TIMEOUT"); err != nil {
		return err
	}
	if cfg.HTTPWriteTimeout, err = duration("HTTP_WRITE_TIMEOUT"); err != nil {
		return err
	}
	if cfg.HTTPIdleTimeout, err = duration("HTTP_IDLE_TIMEOUT"); err != nil {
		return err
	}
	if cfg.GRPCAddr, err = required("GRPC_ADDR"); err != nil {
		return err
	}
	return nil
}

func parseDatabase(cfg *Config) error {
	var err error
	if cfg.DatabaseURL, err = required("DATABASE_URL"); err != nil {
		return err
	}
	if cfg.DatabaseMaxConns, err = positiveInt32("DATABASE_MAX_CONNS"); err != nil {
		return err
	}
	if cfg.DatabaseMinConns, err = nonNegativeInt32("DATABASE_MIN_CONNS"); err != nil {
		return err
	}
	if cfg.DatabaseMinConns > cfg.DatabaseMaxConns {
		return fmt.Errorf("DATABASE_MIN_CONNS must not exceed DATABASE_MAX_CONNS")
	}
	if cfg.DatabaseMaxConnLifetime, err = duration("DATABASE_MAX_CONN_LIFETIME"); err != nil {
		return err
	}
	if cfg.DatabaseConnectTimeout, err = duration("DATABASE_CONNECT_TIMEOUT"); err != nil {
		return err
	}
	if cfg.DatabaseQueryTimeout, err = duration("DATABASE_QUERY_TIMEOUT"); err != nil {
		return err
	}
	if cfg.IdempotencyTTL, err = duration("IDEMPOTENCY_TTL"); err != nil {
		return err
	}
	return nil
}

func parseTelemetry(cfg *Config) error {
	var err error
	if cfg.OTELServiceName, err = required("OTEL_SERVICE_NAME"); err != nil {
		return err
	}
	if cfg.OTELEndpoint, err = required("OTEL_EXPORTER_OTLP_ENDPOINT"); err != nil {
		return err
	}
	if cfg.OTELProtocol, err = required("OTEL_EXPORTER_OTLP_PROTOCOL"); err != nil {
		return err
	}
	if cfg.OTELResourceAttributes, err = required("OTEL_RESOURCE_ATTRIBUTES"); err != nil {
		return err
	}
	if cfg.OTELTracesSampler, err = required("OTEL_TRACES_SAMPLER"); err != nil {
		return err
	}
	return nil
}

func parsePositions(cfg *Config) error {
	var err error
	if cfg.PositionCheckInterval, err = duration("POSITION_CHECK_INTERVAL"); err != nil {
		return err
	}
	if cfg.PositionStaleAfter, err = duration("POSITION_STALE_AFTER"); err != nil {
		return err
	}
	if cfg.PositionWorkers, err = positiveInt("POSITION_WORKERS"); err != nil {
		return err
	}
	if cfg.PositionQueueSize, err = positiveInt("POSITION_QUEUE_SIZE"); err != nil {
		return err
	}
	if cfg.PositionScanBatchSize, err = positiveInt("POSITION_SCAN_BATCH_SIZE"); err != nil {
		return err
	}
	if cfg.PushGRPCAddr, err = required("PUSH_GRPC_ADDR"); err != nil {
		return err
	}
	if cfg.PushRequestTimeout, err = duration("PUSH_REQUEST_TIMEOUT"); err != nil {
		return err
	}
	return nil
}

func parseBroker(cfg *Config) error {
	var err error
	if cfg.BrokerBrokers, err = required("BROKER_BROKERS"); err != nil {
		return err
	}
	if cfg.BrokerTimeout, err = duration("BROKER_TIMEOUT"); err != nil {
		return err
	}
	if cfg.TripEventsTopic, err = required("TRIP_EVENTS_TOPIC"); err != nil {
		return err
	}
	if cfg.TripCommandsTopic, err = required("TRIP_COMMANDS_TOPIC"); err != nil {
		return err
	}
	if cfg.TripCommandsDLQTopic, err = required("TRIP_COMMANDS_DLQ_TOPIC"); err != nil {
		return err
	}
	if cfg.ConsumerGroup, err = required("CONSUMER_GROUP"); err != nil {
		return err
	}
	return nil
}

func required(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return "", fmt.Errorf("required environment variable %s is not set", key)
	}
	return value, nil
}

func duration(key string) (time.Duration, error) {
	raw, err := required(key)
	if err != nil {
		return 0, err
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("environment variable %s must be a duration: %w", key, err)
	}
	if value <= 0 {
		return 0, fmt.Errorf("environment variable %s must be greater than 0", key)
	}
	return value, nil
}

func positiveInt32(key string) (int32, error) {
	value, err := parseInt32(key)
	if err != nil {
		return 0, err
	}
	if value < 1 {
		return 0, fmt.Errorf("environment variable %s must be greater than 0", key)
	}
	return value, nil
}

func positiveInt(key string) (int, error) {
	raw, err := required(key)
	if err != nil {
		return 0, err
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("environment variable %s must be an integer: %w", key, err)
	}
	if value < 1 {
		return 0, fmt.Errorf("environment variable %s must be greater than 0", key)
	}
	return value, nil
}

func nonNegativeInt32(key string) (int32, error) {
	value, err := parseInt32(key)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, fmt.Errorf("environment variable %s must be greater than or equal to 0", key)
	}
	return value, nil
}

func parseInt32(key string) (int32, error) {
	raw, err := required(key)
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("environment variable %s must be an integer: %w", key, err)
	}
	return int32(value), nil
}

func logLevel(key string) (slog.Level, error) {
	raw, err := required(key)
	if err != nil {
		return 0, err
	}
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("environment variable %s must be one of debug, info, warn, error", key)
	}
}
