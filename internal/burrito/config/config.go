package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

type Config struct {
	Runner     RunnerConfig     `mapstructure:"runner"`
	Controller ControllerConfig `mapstructure:"controller"`
	Datastore  DatastoreConfig  `mapstructure:"datastore"`
	Server     ServerConfig     `mapstructure:"server"`
	Hermitcrab HermitcrabConfig `mapstructure:"hermitcrab"`
}

type DatastoreConfig struct {
	Hostname                  string        `mapstructure:"hostname"`
	Addr                      string        `mapstructure:"addr"`
	TLS                       bool          `mapstructure:"tls"`
	CertificateSecretName     string        `mapstructure:"certificateSecretName"`
	Storage                   StorageConfig `mapstructure:"storage"`
	AuthorizedServiceAccounts []string      `mapstructure:"serviceAccounts"`
	// TenantServiceAccounts may only access datastore artifacts of their own namespace
	TenantServiceAccounts []string `mapstructure:"tenantServiceAccounts"`
	LogFormat             string   `mapstructure:"logFormat"`
}

type StorageConfig struct {
	GCS        GCSConfig        `mapstructure:"gcs"`
	S3         S3Config         `mapstructure:"s3"`
	Azure      AzureConfig      `mapstructure:"azure"`
	Mock       bool             `mapstructure:"mock"`
	Encryption EncryptionConfig `mapstructure:"encryption"`
}

type GCSConfig struct {
	Bucket string `mapstructure:"bucket"`
}

type S3Config struct {
	Bucket       string `mapstructure:"bucket"`
	UsePathStyle bool   `mapstructure:"usePathStyle"`
}

type AzureConfig struct {
	StorageAccount string `mapstructure:"storageAccount"`
	Container      string `mapstructure:"container"`
}

type EncryptionConfig struct {
	Enabled bool `mapstructure:"enabled"`
}
type ControllerConfig struct {
	MainNamespace           string                      `mapstructure:"mainNamespace"`
	Namespaces              []string                    `mapstructure:"namespaces"`
	Timers                  ControllerTimers            `mapstructure:"timers"`
	DefaultSyncWindows      []configv1alpha1.SyncWindow `mapstructure:"defaultSyncWindows"`
	TerraformMaxRetries     int                         `mapstructure:"terraformMaxRetries"`
	Types                   []string                    `mapstructure:"types"`
	LeaderElection          LeaderElectionConfig        `mapstructure:"leaderElection"`
	MetricsBindAddress      string                      `mapstructure:"metricsBindAddress"`
	HealthProbeBindAddress  string                      `mapstructure:"healthProbeBindAddress"`
	KubernetesWebhookPort   int                         `mapstructure:"kubernetesWebhookPort"`
	RunParallelism          int                         `mapstructure:"runParallelism"`
	MaxConcurrentReconciles int                         `mapstructure:"maxConcurrentReconciles"`
	MaxConcurrentRunnerPods int                         `mapstructure:"maxConcurrentRunnerPods"`
	LogFormat               string                      `mapstructure:"logFormat"`
	CommitStatus            CommitStatusConfig          `mapstructure:"commitStatus"`
}

// CommitStatusConfig gates the commit statuses the controllers post on the layer's commit.
// They need a GitHub or GitLab API provider: repositories served by the standard git
// provider, or without credentials at all, cannot post any.
type CommitStatusConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

type LeaderElectionConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	ID      string `mapstructure:"id"`
}

type ControllerTimers struct {
	DriftDetection     time.Duration `mapstructure:"driftDetection"`
	OnError            time.Duration `mapstructure:"onError"`
	WaitAction         time.Duration `mapstructure:"waitAction"`
	FailureGracePeriod time.Duration `mapstructure:"failureGracePeriod"`
	RepositorySync     time.Duration `mapstructure:"repositorySync"`
	CredentialsTTL     time.Duration `mapstructure:"credentialsTTL"`
}

type RunnerConfig struct {
	Action                     string      `mapstructure:"action"`
	Layer                      Layer       `mapstructure:"layer"`
	Run                        string      `mapstructure:"run"`
	SSHKnownHostsConfigMapName string      `mapstructure:"sshKnownHostsConfigMapName"`
	Image                      ImageConfig `mapstructure:"image"`
	RunnerBinaryPath           string      `mapstructure:"runnerBinaryPath"`
	RepositoryPath             string      `mapstructure:"repositoryPath"`
	Args                       []string    `mapstructure:"args"`
	Command                    []string    `mapstructure:"command"`
}

type ImageConfig struct {
	Repository string `mapstructure:"repository"`
	Tag        string `mapstructure:"tag"`
	PullPolicy string `mapstructure:"pullPolicy"`
}

type Layer struct {
	Name      string `mapstructure:"name"`
	Namespace string `mapstructure:"namespace"`
}

type HermitcrabConfig struct {
	Enabled               bool   `mapstructure:"enabled"`
	CertificateSecretName string `mapstructure:"certificateSecretName"`
	URL                   string `mapstructure:"url"`
}

type SessionConfig struct {
	MaxAge int  `mapstructure:"maxAge"`
	Secure bool `mapstructure:"secure"`
}

type ServerConfig struct {
	Addr      string          `mapstructure:"addr"`
	OIDC      OIDCConfig      `mapstructure:"oidc"`
	BasicAuth BasicAuthConfig `mapstructure:"basicAuth"`
	Session   SessionConfig   `mapstructure:"session"`
	// PublicURL is the externally-reachable URL of the Burrito dashboard, used to build
	// links (e.g. commit status "Details" links) back to it. Empty disables those links.
	PublicURL string `mapstructure:"publicUrl"`
}

type OIDCConfig struct {
	Enabled      bool     `mapstructure:"enabled"`
	IssuerURL    string   `mapstructure:"issuerUrl"`
	ClientID     string   `mapstructure:"clientId"`
	ClientSecret string   `mapstructure:"clientSecret"`
	RedirectURL  string   `mapstructure:"redirectUrl"`
	Scopes       []string `mapstructure:"scopes"`
	// RequiredClaims maps a claim name to the list of values that satisfy it. A user is
	// authorized only if every configured claim has a matching value on the ID token. Empty
	// or absent means no restriction.
	RequiredClaims map[string][]string `mapstructure:"requiredClaims"`
}

type BasicAuthConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

type SecretConfig struct {
	SecretName string `mapstructure:"secretName"`
	SecretKey  string `mapstructure:"secretKey"`
}

const envPrefix = "burrito"

var flagConfigKeys = map[string]string{
	"addr":                       "server.addr",
	"credentials-ttl":            "controller.timers.credentialsTTL",
	"drift-detection-period":     "controller.timers.driftDetection",
	"failure-grace-period":       "controller.timers.failureGracePeriod",
	"health-probe-bind-address":  "controller.healthProbeBindAddress",
	"kubernetes-webhook-port":    "controller.kubernetesWebhookPort",
	"leader-election":            "controller.leaderElection.enabled",
	"leader-election-id":         "controller.leaderElection.id",
	"max-concurrent-reconciles":  "controller.maxConcurrentReconciles",
	"max-concurrent-runner-pods": "controller.maxConcurrentRunnerPods",
	"metrics-bind-address":       "controller.metricsBindAddress",
	"namespaces":                 "controller.namespaces",
	"on-error-period":            "controller.timers.onError",
	"repository-path":            "runner.repositoryPath",
	"repository-sync-period":     "controller.timers.repositorySync",
	"runner-binary-path":         "runner.runnerBinaryPath",
	"ssh-known-hosts-cm-name":    "runner.sshKnownHostsConfigMapName",
	"terraform-max-retries":      "controller.terraformMaxRetries",
	"types":                      "controller.types",
	"wait-action-period":         "controller.timers.waitAction",
}

func ConfigKeyForFlag(flagName string) (string, bool) {
	configKey, ok := flagConfigKeys[flagName]
	return configKey, ok
}

func (c *Config) Load(flags *pflag.FlagSet) error {
	v := viper.New()

	// Opt-out options need their default spelled out here: an absent key would otherwise
	// unmarshal to the zero value and turn the feature off.
	v.SetDefault("controller.commitStatus.enabled", true)

	// burrito looks for configuration files called config.yaml, config.json,
	// config.toml, config.hcl, etc.
	v.SetConfigName("config")

	// burrito looks for configuration files in the common configuration
	// directories, as well as in the current directory.
	v.AddConfigPath("/etc/burrito/")
	v.AddConfigPath("$HOME/.burrito/")
	v.AddConfigPath(".")

	// Viper logs the configuration file it uses, if any.
	if err := v.ReadInConfig(); err == nil {
		fmt.Fprintf(os.Stderr, "Using config file: %s\n", v.ConfigFileUsed())
	}

	// burrito can be configured with environment variables that start with
	// burrito_.
	v.SetEnvPrefix(envPrefix)
	v.AutomaticEnv()

	// Options with dashes in flag names have underscores when set inside a
	// configuration file or with environment variables.
	flags.SetNormalizeFunc(func(fs *pflag.FlagSet, name string) pflag.NormalizedName {
		name = strings.ReplaceAll(name, "-", "_")
		return pflag.NormalizedName(name)
	})
	for flagName, configKey := range flagConfigKeys {
		flag := flags.Lookup(flagName)
		if flag == nil {
			continue
		}
		if err := v.BindPFlag(configKey, flag); err != nil {
			fmt.Fprintf(os.Stderr, "Error binding flag %q: %s\n", flagName, err)
			return err
		}
	}

	// Nested configuration options set with environment variables use an
	// underscore as a separator.
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	err := bindEnvironmentVariables(v, *c)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error binding environment variables: %s\n", err)
		return err
	}

	return v.Unmarshal(c)
}

// bindEnvironmentVariables inspects iface's structure and recursively binds its
// fields to environment variables. This is a workaround to a limitation of
// Viper, found here:
// https://github.com/spf13/viper/issues/188#issuecomment-399884438
func bindEnvironmentVariables(v *viper.Viper, iface interface{}, parts ...string) error {
	ifv := reflect.ValueOf(iface)
	ift := reflect.TypeOf(iface)
	for i := 0; i < ift.NumField(); i++ {
		val := ifv.Field(i)
		typ := ift.Field(i)
		tv, ok := typ.Tag.Lookup("mapstructure")
		if !ok {
			continue
		}
		switch val.Kind() {
		case reflect.Struct:
			err := bindEnvironmentVariables(v, val.Interface(), append(parts, tv)...)
			if err != nil {
				return err
			}
		default:
			keyParts := append(parts, tv)
			key := strings.Join(keyParts, ".")
			envName := environmentVariableName(keyParts)
			if value, exists := os.LookupEnv(envName); exists && value != "" {
				v.Set(key, value)
				continue
			}
			err := v.BindEnv(key)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func environmentVariableName(parts []string) string {
	return strings.ToUpper(envPrefix + "_" + strings.Join(parts, "_"))
}

func TestConfig() *Config {
	return &Config{
		Controller: ControllerConfig{
			TerraformMaxRetries:     5,
			MaxConcurrentReconciles: 1,
			MaxConcurrentRunnerPods: 0,
			CommitStatus:            CommitStatusConfig{Enabled: true},
			Timers: ControllerTimers{
				DriftDetection:     20 * time.Minute,
				WaitAction:         5 * time.Minute,
				FailureGracePeriod: 15 * time.Second,
				OnError:            1 * time.Minute,
				RepositorySync:     5 * time.Minute,
				CredentialsTTL:     5 * time.Second,
			},
		},
		Runner: RunnerConfig{
			SSHKnownHostsConfigMapName: "burrito-ssh-known-hosts",
			Layer:                      Layer{},
		},
	}
}
