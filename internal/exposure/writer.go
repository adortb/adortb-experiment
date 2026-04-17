package exposure

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/adortb/adortb-experiment/internal/domain"
)

// ExposureWriter 曝光写入器（支持 Kafka 和 DB 两种后端）
type ExposureWriter interface {
	Write(ctx context.Context, e *domain.Exposure) error
	Close() error
}

// DBWriter 数据库写入器（用于没有 Kafka 的环境）
type DBWriter struct {
	db *sql.DB
}

// NewDBWriter 创建数据库写入器
func NewDBWriter(db *sql.DB) *DBWriter {
	return &DBWriter{db: db}
}

func (w *DBWriter) Write(ctx context.Context, e *domain.Exposure) error {
	const q = `
		INSERT INTO experiment_exposures (experiment_id, variant_name, user_id, exposed_at)
		VALUES ($1, $2, $3, $4)`
	_, err := w.db.ExecContext(ctx, q, e.ExperimentID, e.VariantName, e.UserID, e.ExposedAt)
	return err
}

func (w *DBWriter) Close() error { return nil }

// KafkaMessage Kafka 消息结构
type KafkaMessage struct {
	ExperimentID int64     `json:"experiment_id"`
	VariantName  string    `json:"variant_name"`
	UserID       string    `json:"user_id"`
	ExposedAt    time.Time `json:"exposed_at"`
}

// KafkaProducer Kafka 生产者接口
type KafkaProducer interface {
	Produce(topic string, key []byte, value []byte) error
	Close() error
}

// KafkaWriter Kafka 曝光写入器
type KafkaWriter struct {
	producer KafkaProducer
	topic    string
}

// NewKafkaWriter 创建 Kafka 写入器
func NewKafkaWriter(producer KafkaProducer, topic string) *KafkaWriter {
	return &KafkaWriter{producer: producer, topic: topic}
}

func (w *KafkaWriter) Write(_ context.Context, e *domain.Exposure) error {
	msg := KafkaMessage{
		ExperimentID: e.ExperimentID,
		VariantName:  e.VariantName,
		UserID:       e.UserID,
		ExposedAt:    e.ExposedAt,
	}
	value, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	key := []byte(fmt.Sprintf("%d:%s", e.ExperimentID, e.UserID))
	return w.producer.Produce(w.topic, key, value)
}

func (w *KafkaWriter) Close() error { return w.producer.Close() }

// AsyncWriter 异步曝光写入器（批量缓冲，非阻塞）
type AsyncWriter struct {
	inner  ExposureWriter
	ch     chan *domain.Exposure
	done   chan struct{}
	logger *slog.Logger
}

// NewAsyncWriter 创建异步写入器，bufSize 为缓冲队列大小
func NewAsyncWriter(inner ExposureWriter, bufSize int, logger *slog.Logger) *AsyncWriter {
	w := &AsyncWriter{
		inner:  inner,
		ch:     make(chan *domain.Exposure, bufSize),
		done:   make(chan struct{}),
		logger: logger,
	}
	go w.loop()
	return w
}

func (w *AsyncWriter) Write(_ context.Context, e *domain.Exposure) error {
	select {
	case w.ch <- e:
		return nil
	default:
		// 队列满时静默丢弃，避免阻塞业务
		w.logger.Warn("exposure queue full, dropping", "user_id", e.UserID, "exp_id", e.ExperimentID)
		return nil
	}
}

func (w *AsyncWriter) Close() error {
	close(w.ch)
	<-w.done
	return w.inner.Close()
}

func (w *AsyncWriter) loop() {
	defer close(w.done)
	for e := range w.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := w.inner.Write(ctx, e); err != nil {
			w.logger.Error("exposure write failed", "err", err)
		}
		cancel()
	}
}
