// SPDX-License-Identifier: BSD-2-Clause

package containerServiceInterfaces

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os/exec"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
)

const (
	HostNetwork    = "host"
	DefaultNetwork = "default"
)

type Spec struct {
	// Name renames the container on update: its hostname and the name its
	// network knows it by. CreateRequest's own Name shadows it on create.
	Name           string                   `json:"name,omitempty"`
	Image          string                   `json:"image"`
	OS             string                   `json:"os"`
	Command        []string                 `json:"command"`
	Entrypoint     []string                 `json:"entrypoint"`
	WorkDir        string                   `json:"workDir"`
	User           string                   `json:"user"`
	Hostname       string                   `json:"hostname"`
	Env            []containerModels.EnvVar `json:"env"`
	Network        string                   `json:"network"`
	IP             string                   `json:"ip"`
	Ports          []containerModels.Port   `json:"ports"`
	Mounts         []containerModels.Mount  `json:"mounts"`
	Restart        string                   `json:"restart"`
	RestartRetries uint                     `json:"restartRetries"`
	StopTimeout    uint                     `json:"stopTimeout"`
	Annotations    map[string]string        `json:"annotations"`
	ExtraHosts     []string                 `json:"extraHosts"`
	ShmSize        string                   `json:"shmSize"`
	DevFSRuleset   string                   `json:"devfsRuleset"`
	PullImage      bool                     `json:"pullImage"`
}

func SpecOf(c containerModels.Container) Spec {
	network := HostNetwork
	if c.Network != nil {
		network = c.Network.Name
	}
	return Spec{Name: c.Name, Image: c.Image, OS: c.OS, Command: c.Command, Entrypoint: c.Entrypoint, WorkDir: c.WorkDir,
		User: c.User, Hostname: c.Hostname, Env: c.Env, Network: network, IP: c.IP, Ports: c.Ports, Mounts: c.Mounts,
		Restart: c.Restart, RestartRetries: c.RestartRetries, StopTimeout: c.StopTimeout,
		Annotations: c.Annotations, ExtraHosts: c.ExtraHosts, ShmSize: c.ShmSize, DevFSRuleset: c.DevFSRuleset}
}

type CreateRequest struct {
	OCID        uint   `json:"ocId" binding:"required"`
	Name        string `json:"name" binding:"required"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Pool        string `json:"pool" binding:"required"`
	Spec
	Cores            uint   `json:"cores"`
	Memory           uint64 `json:"memory"`
	StartAtBoot      bool   `json:"startAtBoot"`
	StartOrder       int    `json:"startOrder"`
	StartAfterCreate bool   `json:"startAfterCreate"`
	WebPort          uint16 `json:"webPort"`
	WebHTTPS         bool   `json:"webHttps"`
	CatalogApp       string `json:"catalogApp"`
	Stack            string `json:"stack"`
	StackTitle       string `json:"stackTitle"`
	Service          string `json:"service"`
	// Secrets are the catalog secrets the request was rendered with, by setting.
	Secrets map[string]string `json:"secrets,omitempty"`
}

type CatalogPlan struct {
	Stack      string          `json:"stack"`
	Containers []CreateRequest `json:"containers"`
}

type StackRequest struct {
	Stack       string          `json:"stack" binding:"required"`
	Pool        string          `json:"pool" binding:"required"`
	OCID        uint            `json:"ocId" binding:"required"`
	StartAtBoot bool            `json:"startAtBoot"`
	Containers  []CreateRequest `json:"containers" binding:"required"`
}

type DeleteRequest struct {
	DeleteVolumes bool `json:"deleteVolumes"`
}

type OptionsRequest struct {
	Title        *string `json:"title"`
	Description  *string `json:"description"`
	Cores        *uint   `json:"cores"`
	Memory       *uint64 `json:"memory"`
	StartAtBoot  *bool   `json:"startAtBoot"`
	StartOrder   *int    `json:"startOrder"`
	AutoSnapshot *bool   `json:"autoSnapshot"`
}

type SnapshotRequest struct {
	Name        string `json:"name" binding:"required,max=128"`
	Description string `json:"description" binding:"max=4096"`
}

type SnapshotIDRequest struct {
	SnapshotID uint `json:"snapshotId"`
}

type StackTitleRequest struct {
	Title string `json:"title"`
}

type NetworkRequest struct {
	Name       string `json:"name" binding:"required"`
	Switch     string `json:"switch"`
	Subnet     string `json:"subnet"`
	Gateway    string `json:"gateway"`
	RangeStart string `json:"rangeStart"`
	RangeEnd   string `json:"rangeEnd"`
}

type RegistryCredentialRequest struct {
	Registry string `json:"registry" binding:"required"`
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Check    bool   `json:"check"`
}

type State struct {
	State      string    `json:"state"`
	ExitCode   int       `json:"exitCode"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	IPs        []string  `json:"ips"`
	MACs       []string  `json:"macs"`
}

type ImageInfo struct {
	ID           string   `json:"id"`
	Digest       string   `json:"digest"`
	Size         int64    `json:"size"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	URL          string   `json:"url"`
	ExposedPorts []string `json:"exposedPorts"`
	Volumes      []string `json:"volumes"`
}

type ListItem struct {
	containerModels.Container
	State string `json:"state"`
}

type SimpleList struct {
	OCID       uint   `json:"ocId"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Stack      string `json:"stack"`
	StackTitle string `json:"stackTitle"`
	State      string `json:"state"`
	Update     bool   `json:"update"`
}

type Detail struct {
	containerModels.Container
	Runtime     *State  `json:"runtime"`
	CPUUsage    float64 `json:"cpuUsage"`
	MemoryUsage float64 `json:"memoryUsage"`
}

type Image struct {
	ID         string          `json:"id"`
	Names      []string        `json:"names"`
	Previous   string          `json:"previous,omitempty"`
	OS         string          `json:"os"`
	Size       int64           `json:"size"`
	Created    time.Time       `json:"created"`
	Containers []uint          `json:"containers"`
	Snapshots  []ImageSnapshot `json:"snapshots"`
	Digests    []string        `json:"-"`
}

type ImageSnapshot struct {
	ID    uint   `json:"id"`
	OCID  uint   `json:"ocId"`
	Stack string `json:"stack,omitempty"`
	Name  string `json:"name"`
}

const (
	ImagePullRunning = "running"
	ImagePullSuccess = "success"
	ImagePullFailed  = "failed"
)

type ImagePull struct {
	ID         string     `json:"id"`
	Pool       string     `json:"pool"`
	Image      string     `json:"image"`
	OS         string     `json:"os"`
	Status     string     `json:"status"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type CatalogApp struct {
	Source      string           `json:"source"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Category    string           `json:"category"`
	Description string           `json:"description"`
	Version     string           `json:"version"`
	OS          string           `json:"os"`
	Variants    []CatalogVariant `json:"variants"`
	Stack       bool             `json:"stack"`
}

type CatalogVariant struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Image   string `json:"image"`
	Default bool   `json:"default"`
}

type CatalogVariable struct {
	Name        string            `json:"name"`
	Label       string            `json:"label"`
	Hint        string            `json:"hint,omitempty"`
	Type        string            `json:"type"`
	Placeholder string            `json:"placeholder,omitempty"`
	Default     string            `json:"default"`
	Optional    bool              `json:"optional"`
	Advanced    bool              `json:"advanced"`
	Volume      string            `json:"volume"`
	Owner       string            `json:"owner,omitempty"`
	Protocol    string            `json:"protocol,omitempty"`
	Target      string            `json:"target,omitempty"`
	Folders     []string          `json:"folders,omitempty"`
	Values      map[string]string `json:"values,omitempty"`
}

type UsedPort struct {
	Protocol string `json:"protocol"`
	Port     uint16 `json:"port"`
	Address  string `json:"address"`
	By       string `json:"by"`
}

type CatalogChoice struct {
	ID      string                `json:"id"`
	Label   string                `json:"label"`
	Doc     string                `json:"doc"`
	Default string                `json:"default"`
	Options []CatalogChoiceOption `json:"options"`
}

type CatalogChoiceOption struct {
	ID    string            `json:"id"`
	Label string            `json:"label"`
	Doc   string            `json:"doc"`
	Adds  []string          `json:"adds"`
	Drops []string          `json:"drops"`
	Ask   []CatalogVariable `json:"ask"`
}

type CatalogTemplate struct {
	App        CatalogApp        `json:"app"`
	Variables  []CatalogVariable `json:"variables"`
	Choices    []CatalogChoice   `json:"choices"`
	Containers []string          `json:"containers"`
	Stack      string            `json:"stack,omitempty"`
}

type CatalogRenderRequest struct {
	Variant string            `json:"variant"`
	Values  map[string]string `json:"values"`
	Choices map[string]string `json:"choices"`
	// Stack names a stack app's install in place of the app's ID, so it can be
	// installed more than once.
	Stack string `json:"stack"`
}

type BackupSources struct {
	Stack    string                    `json:"stack"`
	Members  []uint                    `json:"members"`
	Datasets []string                  `json:"datasets"`
	Skipped  []containerModels.Skipped `json:"skipped"`
}

type RestoreMember struct {
	OCID   uint
	Source uint
	Pool   string
	Root   string
}

type RestoreCopy struct {
	Stack  string `json:"stack,omitempty"`
	Subnet string `json:"subnet,omitempty"`
}

type RestoreRequest struct {
	Members []RestoreMember
	New     bool
	Migrate bool
	Copy    *RestoreCopy
}

var ErrRestoredNotStarted = errors.New("container_not_started_after_restore")

type Restore interface {
	Members() []uint
	Stop(ctx context.Context) error
	Apply(ctx context.Context) ([]string, error)
	Abort(ctx context.Context) error
}

type BackupService interface {
	BackupSources(ctx context.Context, ocid uint) (BackupSources, error)
	PrepareBackup(ctx context.Context, ocid uint, images bool) error
	StopForBackup(ctx context.Context, ocid uint) (func(context.Context) error, error)
	CheckBackupSnapshot(ctx context.Context, members []uint, snapshot string) error
	FreeOCIDs(ctx context.Context, from uint, count int) ([]uint, error)
	PrepareRestore(ctx context.Context, req RestoreRequest) (Restore, error)
}

type MigrationNetwork struct {
	Name       string   `json:"name"`
	Switch     string   `json:"switch,omitempty"`
	Subnet     string   `json:"subnet"`
	Gateway    string   `json:"gateway"`
	RangeStart string   `json:"rangeStart,omitempty"`
	RangeEnd   string   `json:"rangeEnd,omitempty"`
	Addresses  []string `json:"addresses,omitempty"`
	Stack      bool     `json:"stack,omitempty"`
}

func (n MigrationNetwork) SubnetMovable() bool {
	return n.Stack && n.Switch == "" && len(n.Addresses) == 0
}

type MigrationImage struct {
	Pool   string `json:"pool"`
	Image  string `json:"image"`
	Digest string `json:"digest,omitempty"`
	OS     string `json:"os,omitempty"`
}

type MigrationTarget struct {
	Members  []uint                 `json:"members"`
	Stack    string                 `json:"stack,omitempty"`
	Names    []string               `json:"names"`
	Pools    []string               `json:"pools"`
	Networks []MigrationNetwork     `json:"networks"`
	Ports    []containerModels.Port `json:"ports"`
	Images   []MigrationImage       `json:"images"`
}

func (t MigrationTarget) MapPools(pools map[string]string) MigrationTarget {
	mapped := t
	mapped.Pools = make([]string, len(t.Pools))
	for i, pool := range t.Pools {
		mapped.Pools[i] = cmp.Or(pools[pool], pool)
	}
	mapped.Images = make([]MigrationImage, len(t.Images))
	for i, image := range t.Images {
		image.Pool = cmp.Or(pools[image.Pool], image.Pool)
		mapped.Images[i] = image
	}
	return mapped
}

type MigrationSource struct {
	Members  []uint
	Stack    string
	Roots    []string
	Blockers []string
	Target   MigrationTarget
}

type MigrationImport struct {
	Members  []RestoreMember
	Networks []MigrationNetwork
}

type MigrationService interface {
	MigrationSource(ctx context.Context, ocid uint) (MigrationSource, error)
	WriteMigrationMetadata(ctx context.Context, members []uint) error
	RunningMembers(ctx context.Context, members []uint) ([]uint, error)
	StopForMigration(ctx context.Context, members []uint) error
	RetireMigrated(ctx context.Context, members []uint) error
	CheckMigrationTarget(ctx context.Context, target MigrationTarget) ([]string, error)
	PrepareMigrationTarget(ctx context.Context, target MigrationTarget) error
	ImportMigrated(ctx context.Context, req MigrationImport) ([]string, error)
	StartMigrated(ctx context.Context, members []uint) error
}

// Console is an interactive shell in a container.
type Console interface {
	io.ReadWriteCloser
	Resize(rows, cols uint16) error
}

type ContainerServiceInterface interface {
	List(ctx context.Context) ([]ListItem, error)
	Get(ctx context.Context, ocid uint) (Detail, error)
	ImageInfo(ctx context.Context, ocid uint) (ImageInfo, error)
	Logs(ctx context.Context, ocid uint, tail uint) (string, error)
	Usage(ctx context.Context, ocid uint, step db.GFSStep) ([]containerModels.Stats, error)
	UsageBootstrap(ctx context.Context, ocid uint) (db.StatsBootstrap[containerModels.Stats], error)
	Command(ctx context.Context, ocid uint, args ...string) (*exec.Cmd, error)
	Console(ctx context.Context, ocid uint, shell string, rows, cols uint16) (Console, error)
	UpdateOptions(ctx context.Context, ocid uint, req OptionsRequest) error
	ListSnapshots(ctx context.Context, ocid uint) ([]containerModels.Snapshot, error)
	RenameStack(ctx context.Context, stack, title string) error
	CheckImageUpdates(ctx context.Context) error

	UsedPorts(ctx context.Context, exceptOCID uint) ([]UsedPort, error)

	ListNetworks(ctx context.Context) ([]containerModels.Network, error)
	NetworkSwitchName(ctx context.Context, name string) (string, error)
	CreateNetwork(ctx context.Context, req NetworkRequest) (containerModels.Network, error)
	DeleteNetwork(ctx context.Context, id uint) error

	ListImages(ctx context.Context, pool string) ([]Image, error)
	PullImage(ctx context.Context, pool, image, os string) error
	RemoveImage(ctx context.Context, pool, id string) error
	PruneImages(ctx context.Context, pool string) error
	StartPull(ctx context.Context, pool, image, os string) (ImagePull, error)
	Pulls(pool string) []ImagePull
	DismissPull(pool, id string) error

	Catalog(ctx context.Context) ([]CatalogApp, error)
	CatalogTemplate(ctx context.Context, source, id string) (CatalogTemplate, error)
	CatalogIcon(ctx context.Context, source, id string) (string, error)
	RenderCatalogApp(ctx context.Context, source, id string, req CatalogRenderRequest) (CatalogPlan, error)

	ListRegistryCredentials(ctx context.Context) ([]containerModels.RegistryCredential, error)
	SaveRegistryCredential(ctx context.Context, req RegistryCredentialRequest) (containerModels.RegistryCredential, error)
	DeleteRegistryCredential(ctx context.Context, id uint) error
}
