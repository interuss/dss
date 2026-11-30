package params

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func parseIntOrDefault(port string, defaultPort int64) int64 {
	p, err := strconv.ParseInt(port, 10, 16)
	if err != nil {
		p = defaultPort
	}
	return p
}

// ConnectParametersFromMap constructs a ConnectParameters instance from m.
func connectParametersFromMap(m map[string]string) ConnectParameters {
	return ConnectParameters{
		ApplicationName: m["application_name"],
		DBName:          m["db_name"],
		Host:            m["host"],
		Port:            int(parseIntOrDefault(m["port"], 0)),
		Credentials: Credentials{
			Username: m["user"],
		},
		SSL: SSL{
			Mode: m["ssl_mode"],
			Dir:  m["ssl_dir"],
		},
		MaxOpenConns:       int(parseIntOrDefault(m["datastore_max_open_conns"], 4)),
		MaxConnIdleSeconds: int(parseIntOrDefault(m["datastore_max_conn_idle_secs"], 40)),
	}
}

func TestBuildDSN(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]string
		want   string
	}{
		{
			name: "valid URI",
			params: map[string]string{
				"host":     "localhost",
				"port":     "26257",
				"user":     "root",
				"ssl_mode": "enable",
				"ssl_dir":  "/tmp",
			},
			want: "application_name=dss host=localhost pool_max_conns=4 port=26257 sslcert=/tmp/client.root.crt sslkey=/tmp/client.root.key sslmode=enable sslrootcert=/tmp/ca.crt user=root",
		},
		{
			name: "missing host",
			params: map[string]string{
				"port":     "26257",
				"user":     "root",
				"ssl_mode": "enable",
				"ssl_dir":  "/tmp",
			},
			want: "",
		},
		{
			name: "missing port",
			params: map[string]string{
				"host":     "localhost",
				"user":     "root",
				"ssl_mode": "enable",
				"ssl_dir":  "/tmp",
			},
			want: "",
		},
		{
			name: "missing user",
			params: map[string]string{
				"host":     "localhost",
				"port":     "26257",
				"ssl_mode": "enable",
				"ssl_dir":  "/tmp",
			},
			want: "",
		},
		{
			name: "missing ssl_mode",
			params: map[string]string{
				"host":    "localhost",
				"port":    "26257",
				"user":    "root",
				"ssl_dir": "/tmp",
			},
			want: "",
		},
		{
			name: "ssl_disabled",
			params: map[string]string{
				"host":     "localhost",
				"port":     "26257",
				"user":     "root",
				"ssl_mode": "disable",
			},
			want: "application_name=dss host=localhost pool_max_conns=4 port=26257 sslmode=disable user=root",
		},
		{
			name: "missing ssl_dir",
			params: map[string]string{
				"host":     "localhost",
				"port":     "26257",
				"user":     "root",
				"ssl_mode": "enable",
			},
			want: "",
		},
	}
	for _, c := range cases {
		got, _ := connectParametersFromMap(c.params).BuildDSN()
		require.Equal(t, c.want, got)
	}
}

func TestFormatDSN(t *testing.T) {
	params := map[string]string{
		"keyA": "valueA",
		"keyB": "valueB",
	}
	require.Equal(t, "keyA=valueA keyB=valueB", formatDSN(params))
}
