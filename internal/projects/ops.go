package projects

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const uniqueViolation = "23505"

var (
	githubPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9._-]+$`)
	gitlabPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9._-]+)+$`)
)

func (s *Service) ProjectCreate(ctx context.Context, in contract.ProjectCreateIn) (contract.ProjectInfo, error) {
	var zero contract.ProjectInfo
	title := strings.TrimSpace(in.Title)
	if !config.ValidProjectID(in.ID) {
		return zero, ops.Invalid("%q is not a valid project id: lowercase letters, digits and hyphens, 2 to 40 characters, starting with a letter, and not global or all", in.ID)
	}
	if title == "" {
		return zero, ops.Invalid("a project needs a title")
	}
	if s.reserved(in.ID) {
		return zero, ops.Conflict("the project id "+in.ID+" is declared or reserved", nil)
	}
	repos, err := s.cleanRepositories(in.Repositories)
	if err != nil {
		return zero, err
	}
	info := infoOf(in.ID, title, repos)
	err = s.write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO projects (id, title, created_by) VALUES ($1, $2, $3)", in.ID, title, actorOf(ctx).Subject); err != nil {
			return err
		}
		if err := insertRepositories(ctx, tx, in.ID, repos); err != nil {
			return err
		}
		return appendEvent(ctx, tx, "project.created", info)
	})
	return info, err
}

func (s *Service) ProjectUpdate(ctx context.Context, in contract.ProjectUpdateIn) (contract.ProjectInfo, error) {
	var zero contract.ProjectInfo
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return zero, ops.Invalid("a project needs a title")
	}
	if _, declared := s.o.Titles[in.ID]; declared {
		return zero, ops.ManagedByCode("the project %s is declared in code and cannot be changed here", in.ID)
	}
	repos, err := s.cleanRepositories(in.Repositories)
	if err != nil {
		return zero, err
	}
	info := infoOf(in.ID, title, repos)
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, in.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE projects SET title = $2, updated_at = now() WHERE id = $1", in.ID, title); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM project_repositories WHERE project_id = $1", in.ID); err != nil {
			return err
		}
		if err := insertRepositories(ctx, tx, in.ID, repos); err != nil {
			return err
		}
		return appendEvent(ctx, tx, "project.updated", info)
	})
	return info, err
}

func (s *Service) ProjectDelete(ctx context.Context, in contract.ProjectDeleteIn) (contract.Ack, error) {
	err := s.write(ctx, func(tx pgx.Tx) error {
		title, err := lockRowTitle(ctx, tx, in.ID)
		switch {
		case errors.Is(err, errNoRow) && s.declared(in.ID):
			return ops.ManagedByCode("the project %s is declared in code and cannot be deleted here", in.ID)
		case errors.Is(err, errNoRow):
			return ops.NotFound("there is no console project %s", in.ID)
		case err != nil:
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM projects WHERE id = $1", in.ID); err != nil {
			return err
		}
		return appendEvent(ctx, tx, "project.deleted", infoOf(in.ID, title, config.ProjectRepositories{}))
	})
	return contract.Ack{OK: err == nil}, err
}

var errNoRow = errors.New("no such project")

func lockRowTitle(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var title string
	err := tx.QueryRow(ctx, "SELECT title FROM projects WHERE id = $1 FOR UPDATE", id).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNoRow
	}
	return title, err
}

func lockRow(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := lockRowTitle(ctx, tx, id)
	if errors.Is(err, errNoRow) {
		return ops.NotFound("there is no console project %s", id)
	}
	return err
}

func (s *Service) declared(id string) bool {
	_, ok := s.o.Titles[id]
	return ok
}

func (s *Service) reserved(id string) bool {
	return s.declared(id) || slices.Contains(s.o.Reserved, id)
}

func (s *Service) write(ctx context.Context, f func(pgx.Tx) error) error {
	if s.o.Store == nil {
		return ops.Unavailable("the project store is not available")
	}
	err := store.InTx(ctx, s.o.Store.pool, f)
	s.o.Store.Invalidate()
	var oe *ops.Error
	var pg *pgconn.PgError
	switch {
	case err == nil, errors.As(err, &oe):
		return err
	case errors.As(err, &pg) && pg.Code == uniqueViolation && pg.ConstraintName == "projects_pkey":
		return ops.Conflict("that project id is taken", nil)
	case errors.As(err, &pg) && pg.Code == uniqueViolation:
		return ops.Conflict("a repository is already listed by another console project", nil)
	}
	return ops.Unavailable("the project cannot be saved")
}

func (s *Service) cleanRepositories(in contract.ProjectRepositories) (config.ProjectRepositories, error) {
	var out config.ProjectRepositories
	for _, forge := range []struct {
		name    string
		re      *regexp.Regexp
		in      []string
		into    *[]string
		declare func(config.ProjectRepositories) []string
	}{
		{"GitHub", githubPath, in.GitHub, &out.GitHub, func(p config.ProjectRepositories) []string { return p.GitHub }},
		{"GitLab", gitlabPath, in.GitLab, &out.GitLab, func(p config.ProjectRepositories) []string { return p.GitLab }},
	} {
		for _, path := range forge.in {
			path = strings.TrimSpace(path)
			if !forge.re.MatchString(path) {
				return out, ops.Invalid("%q is not an exact %s repository path", path, forge.name)
			}
			for id, declared := range s.o.Repositories {
				if config.RepositoryListed(forge.declare(declared), path) {
					return out, ops.Conflict("the repository "+path+" is listed by the declared project "+id, nil)
				}
			}
			if lower := strings.ToLower(path); !slices.Contains(*forge.into, lower) {
				*forge.into = append(*forge.into, lower)
			}
		}
	}
	return out, nil
}

func insertRepositories(ctx context.Context, tx pgx.Tx, id string, repos config.ProjectRepositories) error {
	for forge, list := range map[string][]string{"github": repos.GitHub, "gitlab": repos.GitLab} {
		for _, path := range list {
			if _, err := tx.Exec(ctx, "INSERT INTO project_repositories (forge, path, project_id) VALUES ($1, $2, $3)", forge, path, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func infoOf(id, title string, repos config.ProjectRepositories) contract.ProjectInfo {
	return contract.ProjectInfo{ID: id, Title: title, ManagedBy: "console",
		Repositories: contract.ProjectRepositories{GitHub: slices.Clone(repos.GitHub), GitLab: slices.Clone(repos.GitLab)}}
}

func appendEvent(ctx context.Context, tx pgx.Tx, typ string, info contract.ProjectInfo) error {
	_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: "project", ID: info.ID}, Actor: actorOf(ctx), Data: info})
	return err
}

func actorOf(ctx context.Context) *store.Actor {
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return &store.System
	}
	return &store.Actor{Subject: a.Subject, Name: a.Name, Kind: string(a.Kind), Via: string(a.Via), Client: a.Client}
}
