package workitem

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/secretscan"
)

type TaskInput struct {
	TaskID       string   `json:"taskId"`
	Subject      *string  `json:"subject"`
	Description  *string  `json:"description"`
	Owner        *string  `json:"owner"`
	ActiveForm   *string  `json:"activeForm"`
	Status       string   `json:"status"`
	AddBlockedBy []string `json:"addBlockedBy"`
	AddBlocks    []string `json:"addBlocks"`
}

type Task struct {
	ID          string   `json:"id"`
	Subject     string   `json:"subject"`
	Description string   `json:"description"`
	Owner       string   `json:"owner,omitempty"`
	Status      string   `json:"status"`
	Blocks      []string `json:"blocks"`
	BlockedBy   []string `json:"blockedBy"`
}

type TaskUpdate struct {
	Success       bool          `json:"success"`
	TaskID        string        `json:"taskId"`
	UpdatedFields []string      `json:"updatedFields"`
	Error         string        `json:"error,omitempty"`
	StatusChange  *statusChange `json:"statusChange,omitempty"`
}
type statusChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func tasksFromSteps(steps []models.Step) []Task {
	tasks := make([]Task, len(steps))
	index := map[string]int{}
	for i, step := range steps {
		index[step.StepID] = i
		tasks[i] = Task{ID: step.StepID, Subject: step.Description, Description: step.Details, Owner: step.Owner, Status: step.TaskStatus(), Blocks: []string{}, BlockedBy: []string{}}
	}
	for i, step := range steps {
		for _, id := range step.DependsOn {
			if j, ok := index[id]; ok {
				tasks[j].Blocks = append(tasks[j].Blocks, step.StepID)
				tasks[i].BlockedBy = append(tasks[i].BlockedBy, id)
			}
		}
	}
	return tasks
}

func findTask(steps []models.Step, id string) *models.Step {
	for i := range steps {
		if steps[i].StepID == id {
			return &steps[i]
		}
	}
	return nil
}

func (in TaskInput) apply(step *models.Step, result *TaskUpdate) error {
	for _, field := range []struct {
		name          string
		value, target *string
	}{
		{"subject", in.Subject, &step.Description}, {"description", in.Description, &step.Details},
		{"owner", in.Owner, &step.Owner}, {"activeForm", in.ActiveForm, &step.ActiveForm},
	} {
		if field.value == nil {
			continue
		}
		if secretscan.Match([]byte(*field.value)) {
			return fmt.Errorf("task %s looks like it holds a credential", field.name)
		}
		*field.target = *field.value
		result.UpdatedFields = append(result.UpdatedFields, field.name)
	}
	if strings.TrimSpace(step.Description) == "" {
		return errors.New("task subject is required")
	}
	if in.Status != "" {
		switch in.Status {
		case "pending", "in_progress", "completed", "deleted":
			result.StatusChange = &statusChange{step.TaskStatus(), in.Status}
			result.UpdatedFields = append(result.UpdatedFields, "status")
			step.Status = in.Status
			step.Completed = in.Status == "completed"
		default:
			return errors.New("invalid task status")
		}
	}
	return nil
}

func (s TaskStore) Create(in TaskInput) (Task, error) {
	step := models.Step{StepID: newTaskID(), Status: "pending", Agent: s.family.base.Agent}
	if in.Status != "" {
		return Task{}, errors.New("new tasks start pending")
	}
	if err := in.apply(&step, &TaskUpdate{}); err != nil {
		return Task{}, err
	}
	step.Description = strings.TrimSpace(step.Description)
	sanitizeStepText(&step)
	err := s.change(func(n *models.Node) error {
		n.Steps = append(n.Steps, step)
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	return tasksFromSteps([]models.Step{step})[0], nil
}

var errTaskMissing = errors.New("task not found")

func (in TaskInput) dependencies(steps []models.Step, step *models.Step, r *TaskUpdate) error {
	for _, group := range []struct {
		name string
		ids  []string
	}{{"addBlockedBy", in.AddBlockedBy}, {"addBlocks", in.AddBlocks}} {
		for _, id := range group.ids {
			other := findTask(steps, id)
			if other == nil {
				return errTaskMissing
			}
			if other == step {
				return errors.New("a task cannot block itself")
			}
			target, blocker := step, other
			if group.name == "addBlocks" {
				target, blocker = other, step
			}
			if !slices.Contains(target.DependsOn, blocker.StepID) {
				target.DependsOn = append(target.DependsOn, blocker.StepID)
			}
		}
		if len(group.ids) > 0 {
			r.UpdatedFields = append(r.UpdatedFields, group.name)
		}
	}
	return nil
}

func (s TaskStore) Update(in TaskInput) (TaskUpdate, error) {
	r := TaskUpdate{TaskID: in.TaskID, UpdatedFields: []string{}}
	err := s.change(func(n *models.Node) error {
		step := findTask(n.Steps, in.TaskID)
		if step == nil {
			return errTaskMissing
		}
		if err := in.apply(step, &r); err != nil {
			return err
		}
		if in.Status != "deleted" {
			return in.dependencies(n.Steps, step, &r)
		}
		n.Steps = slices.DeleteFunc(n.Steps, func(x models.Step) bool { return x.StepID == in.TaskID })
		for i := range n.Steps {
			n.Steps[i].DependsOn = slices.DeleteFunc(n.Steps[i].DependsOn, func(id string) bool { return id == in.TaskID })
		}
		return nil
	})
	if errors.Is(err, errTaskMissing) {
		return TaskUpdate{TaskID: in.TaskID, UpdatedFields: []string{}, Error: err.Error()}, nil
	}
	r.Success = err == nil
	return r, err
}
