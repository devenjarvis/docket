package shape

import (
	"path"
	"slices"
	"strings"

	"github.com/devenjarvis/docket/internal/model"
)

// entryFolders and entryFiles put a module in the In lane: a folder in its
// path, or its file's name without the extension.
var (
	entryFolders = []string{"cmd", "cli", "api", "handlers", "routes"}
	entryFiles   = []string{"main", "server", "handler", "handlers", "router", "routes"}
)

// The outside packages that talk to a database, queue, cache or cloud
// service, by language. A package is on a list when its import is the
// entry or under it ("github.com/jackc/pgx" covers ".../pgx/v5"); a JS
// entry ending in "/*" covers a whole scope.
var (
	goStores = []string{
		// databases
		"database/sql", "github.com/jackc/pgx", "github.com/jackc/pgconn", "github.com/lib/pq",
		"github.com/go-sql-driver/mysql", "github.com/mattn/go-sqlite3", "modernc.org/sqlite",
		"github.com/jmoiron/sqlx", "gorm.io/gorm", "entgo.io/ent", "github.com/uptrace/bun",
		"go.mongodb.org/mongo-driver", "github.com/gocql/gocql", "go.etcd.io/bbolt",
		"github.com/dgraph-io/badger", "github.com/cockroachdb/pebble", "github.com/elastic/go-elasticsearch",
		"github.com/ClickHouse/clickhouse-go", "go.etcd.io/etcd/client",
		// caches
		"github.com/redis/go-redis", "github.com/go-redis/redis", "github.com/gomodule/redigo",
		"github.com/bradfitz/gomemcache", "github.com/valkey-io/valkey-go",
		// queues
		"github.com/segmentio/kafka-go", "github.com/IBM/sarama", "github.com/Shopify/sarama",
		"github.com/confluentinc/confluent-kafka-go", "github.com/twmb/franz-go", "github.com/nats-io/nats.go",
		"github.com/rabbitmq/amqp091-go", "github.com/streadway/amqp", "github.com/hibiken/asynq",
		// cloud SDKs
		"github.com/aws/aws-sdk-go", "github.com/aws/aws-sdk-go-v2", "cloud.google.com/go",
		"github.com/Azure/azure-sdk-for-go", "firebase.google.com/go",
	}
	jsStores = []string{
		// databases
		"pg", "pg-promise", "postgres", "@neondatabase/serverless", "@vercel/postgres", "mysql", "mysql2",
		"@planetscale/database", "sqlite3", "better-sqlite3", "@libsql/client", "mongodb", "mongoose",
		"@prisma/client", "knex", "sequelize", "typeorm", "drizzle-orm", "kysely", "mssql", "oracledb",
		"cassandra-driver", "@elastic/elasticsearch", "@clickhouse/client", "@supabase/supabase-js", "dynamoose",
		// caches
		"redis", "ioredis", "@redis/client", "@upstash/redis", "@vercel/kv", "memcached",
		// queues
		"kafkajs", "amqplib", "amqp-connection-manager", "bull", "bullmq", "bee-queue", "nats", "@nats-io/*",
		// cloud SDKs
		"aws-sdk", "@aws-sdk/*", "@google-cloud/*", "@azure/*", "firebase-admin",
	}
	pyStores = []string{
		// databases
		"sqlite3", "psycopg", "psycopg2", "asyncpg", "pymysql", "MySQLdb", "mysql.connector", "aiomysql",
		"sqlalchemy", "sqlmodel", "peewee", "tortoise", "django.db", "databases", "pymongo", "motor",
		"cassandra", "elasticsearch", "clickhouse_driver", "supabase",
		// caches
		"redis", "aioredis", "pymemcache", "memcache",
		// queues
		"kafka", "confluent_kafka", "aiokafka", "pika", "aio_pika", "celery", "nats", "rq",
		// cloud SDKs
		"boto3", "botocore", "aioboto3", "google.cloud", "azure", "firebase_admin",
	}
)

// usesStore says an outside package, as a file in the language imports it,
// is one that talks to a database, queue, cache or cloud service.
func usesStore(lang, pkg string) bool {
	switch lang {
	case langGo:
		return slices.ContainsFunc(goStores, func(s string) bool { return pkg == s || strings.HasPrefix(pkg, s+"/") })
	case langPy:
		return slices.ContainsFunc(pyStores, func(s string) bool { return pkg == s || strings.HasPrefix(pkg, s+".") })
	case langJS:
		name := jsPackage(pkg)
		return slices.ContainsFunc(jsStores, func(s string) bool {
			if scope, ok := strings.CutSuffix(s, "/*"); ok {
				return strings.HasPrefix(name, scope+"/")
			}
			return name == s
		})
	}
	return false
}

// jsPackage is the package a specifier names: "@scope/name" or "name",
// without a "node:" prefix or a path into the package.
func jsPackage(spec string) string {
	spec = strings.TrimPrefix(spec, "node:")
	parts := strings.Split(spec, "/")
	if strings.HasPrefix(spec, "@") && len(parts) > 1 {
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

// laneOf is a module's lane by rule: In for an entry point, Stores and
// outside for code that uses a store's package, Logic for the rest.
func laneOf(m *Module) string {
	if m.Main {
		return model.LaneIn
	}
	folders := strings.Split(m.Name, "/")
	if !goModule(m) {
		folders = folders[:len(folders)-1]
	}
	for _, f := range folders {
		if slices.Contains(entryFolders, f) {
			return model.LaneIn
		}
	}
	for _, f := range m.Files {
		if slices.Contains(entryFiles, strings.TrimSuffix(path.Base(f), path.Ext(f))) {
			return model.LaneIn
		}
	}
	for _, f := range m.Files {
		lang := langOf(f)
		for _, o := range m.Outside {
			if usesStore(lang, o) {
				return model.LaneStores
			}
		}
	}
	return model.LaneLogic
}

// goModule says a module is a Go package's folder: its files sit in the
// folder it is named for.
func goModule(m *Module) bool {
	for _, f := range m.Files {
		if path.Dir(f) != m.Name {
			return false
		}
	}
	return len(m.Files) > 0
}

// laneOrder ranks the lanes in the order the page shows them.
var laneOrder = map[string]int{model.LaneIn: 0, model.LaneLogic: 1, model.LaneStores: 2}

// majorityLane is the lane most of the lanes are in; a tie goes to In,
// then Stores and outside, then Logic.
func majorityLane(lanes []string) string {
	count := map[string]int{}
	for _, l := range lanes {
		count[l]++
	}
	best, most := model.LaneLogic, -1
	for _, l := range []string{model.LaneIn, model.LaneStores, model.LaneLogic} {
		if count[l] > most {
			best, most = l, count[l]
		}
	}
	return best
}
