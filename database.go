package main

import (
	"context"
	"log/slog"
)

// databaseStub — заглушка подключения к базе данных.
//
// Реальное соединение не открывается, SQL-запросы никуда не отправляются и
// не меняют состояние. Заглушка нужна, чтобы приложение компилировалось,
// проходило проверку готовности и могло быть заменено настоящим клиентом БД
// без изменения HTTP-слоя.
type databaseStub struct {
	dsn string
}

func newDatabaseStub(dsn string) *databaseStub {
	if dsn == "" {
		dsn = "postgres://stub@localhost:5432/herbarium?sslmode=disable"
	}
	slog.Info("🗄️ используется заглушка БД: соединение не устанавливается")
	return &databaseStub{dsn: dsn}
}

// Ping всегда успешен, пока жив контекст запроса.
func (db *databaseStub) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

// Close не освобождает никаких ресурсов, потому что они не выделялись.
func (db *databaseStub) Close() error {
	return nil
}

// Exec — no-op заглушка выполнения запроса. Не имеет побочных эффектов.
func (db *databaseStub) Exec(ctx context.Context, query string, args ...any) (int64, error) {
	_ = ctx
	_ = query
	_ = args
	return 0, nil
}

// Query — no-op заглушка чтения. Всегда возвращает пустой результат.
func (db *databaseStub) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	_ = ctx
	_ = query
	_ = args
	return []map[string]any{}, nil
}
