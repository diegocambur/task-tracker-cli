// Task Tracker: gestor de tareas por línea de comandos con persistencia en ./tasks.json.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	tasksFile = "tasks.json"

	statusTodo       = "todo"
	statusInProgress = "in-progress"
	statusDone       = "done"

	usage = `Usage:
  task-cli add "<description>"
  task-cli update <id> "<new_description>"
  task-cli delete <id>
  task-cli mark-in-progress <id>
  task-cli mark-done <id>
  task-cli list [todo|in-progress|done]`
)

// Task representa una tarea tal como se guarda en tasks.json.
type Task struct {
	ID          int       `json:"id"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// run carga las tareas y despacha el comando solicitado.
func run(args []string, out io.Writer) error {
	// Se carga antes de validar el comando para que tasks.json
	// se cree en cualquier ejecución.
	tasks, err := loadTasks(tasksFile)
	if err != nil {
		return err
	}

	if len(args) == 0 {
		return fmt.Errorf("missing command\n%s", usage)
	}

	command, params := args[0], args[1:]

	switch command {
	case "add":
		return addTask(tasks, params, out)
	case "update":
		return updateTask(tasks, params, out)
	case "delete":
		return deleteTask(tasks, params, out)
	case "mark-in-progress":
		return markTask(tasks, params, statusInProgress, out)
	case "mark-done":
		return markTask(tasks, params, statusDone, out)
	case "list":
		return listTasks(tasks, params, out)
	default:
		return fmt.Errorf("unknown command %q\n%s", command, usage)
	}
}

func addTask(tasks []Task, params []string, out io.Writer) error {
	if len(params) != 1 {
		return fmt.Errorf("add expects exactly one description\n%s", usage)
	}

	description, err := parseDescription(params[0])
	if err != nil {
		return err
	}

	timestamp := now()
	task := Task{
		ID:          nextID(tasks),
		Description: description,
		Status:      statusTodo,
		CreatedAt:   timestamp,
		UpdatedAt:   timestamp,
	}

	if err := saveTasks(tasksFile, append(tasks, task)); err != nil {
		return err
	}

	fmt.Fprintf(out, "Task added successfully (ID: %d)\n", task.ID)
	return nil
}

func updateTask(tasks []Task, params []string, out io.Writer) error {
	if len(params) != 2 {
		return fmt.Errorf("update expects an ID and a description\n%s", usage)
	}

	index, err := findTask(tasks, params[0])
	if err != nil {
		return err
	}

	description, err := parseDescription(params[1])
	if err != nil {
		return err
	}

	tasks[index].Description = description
	tasks[index].UpdatedAt = now()

	if err := saveTasks(tasksFile, tasks); err != nil {
		return err
	}

	fmt.Fprintf(out, "Task updated successfully (ID: %d)\n", tasks[index].ID)
	return nil
}

func deleteTask(tasks []Task, params []string, out io.Writer) error {
	if len(params) != 1 {
		return fmt.Errorf("delete expects exactly one ID\n%s", usage)
	}

	index, err := findTask(tasks, params[0])
	if err != nil {
		return err
	}

	id := tasks[index].ID
	tasks = append(tasks[:index], tasks[index+1:]...)

	if err := saveTasks(tasksFile, tasks); err != nil {
		return err
	}

	fmt.Fprintf(out, "Task deleted successfully (ID: %d)\n", id)
	return nil
}

func markTask(tasks []Task, params []string, status string, out io.Writer) error {
	if len(params) != 1 {
		return fmt.Errorf("mark-%s expects exactly one ID\n%s", status, usage)
	}

	index, err := findTask(tasks, params[0])
	if err != nil {
		return err
	}

	tasks[index].Status = status
	tasks[index].UpdatedAt = now()

	if err := saveTasks(tasksFile, tasks); err != nil {
		return err
	}

	fmt.Fprintf(out, "Task marked as %s (ID: %d)\n", status, tasks[index].ID)
	return nil
}

func listTasks(tasks []Task, params []string, out io.Writer) error {
	if len(params) > 1 {
		return fmt.Errorf("list accepts at most one status\n%s", usage)
	}

	filter := ""
	if len(params) == 1 {
		filter = params[0]
		if !isValidStatus(filter) {
			return fmt.Errorf("invalid status %q (use todo, in-progress or done)", filter)
		}
	}

	var selected []Task
	for _, task := range tasks {
		if filter == "" || task.Status == filter {
			selected = append(selected, task)
		}
	}

	if len(selected) == 0 {
		fmt.Fprintln(out, "No tasks found.")
		return nil
	}

	// Un salto de línea o tabulador en la descripción rompería la tabla.
	cleaner := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ", "\v", " ", "\f", " ")

	table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "ID\tEstado\tDescripción\tÚltima actualización")
	for _, task := range selected {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\n",
			task.ID,
			task.Status,
			cleaner.Replace(task.Description),
			task.UpdatedAt.Local().Format("2006-01-02 15:04:05"),
		)
	}
	return table.Flush()
}

// loadTasks lee el archivo; lo inicializa si no existe o está vacío.
// Un archivo corrupto produce un error y se deja intacto.
func loadTasks(path string) ([]Task, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Task{}, saveTasks(path, []Task{})
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}

	if len(bytes.TrimSpace(data)) == 0 {
		return []Task{}, saveTasks(path, []Task{})
	}

	var tasks []Task
	if err := json.Unmarshal(data, &tasks); err != nil {
		return nil, corruptError(path, err)
	}
	if tasks == nil { // el archivo contenía "null"
		return nil, corruptError(path, errors.New("expected a JSON array"))
	}
	if err := validateTasks(tasks); err != nil {
		return nil, corruptError(path, err)
	}
	return tasks, nil
}

func corruptError(path string, cause error) error {
	return fmt.Errorf("%s is corrupted: %w\nThe file was not modified. Fix it, or rename it to start over", path, cause)
}

// validateTasks rechaza JSON sintácticamente válido pero con datos inconsistentes.
func validateTasks(tasks []Task) error {
	seen := make(map[int]bool, len(tasks))
	for _, task := range tasks {
		if task.ID <= 0 {
			return fmt.Errorf("invalid task ID %d", task.ID)
		}
		if seen[task.ID] {
			return fmt.Errorf("duplicate task ID %d", task.ID)
		}
		if !isValidStatus(task.Status) {
			return fmt.Errorf("task %d has invalid status %q", task.ID, task.Status)
		}
		seen[task.ID] = true
	}
	return nil
}

// saveTasks escribe en un archivo temporal y luego lo renombra, para no
// dejar tasks.json a medias si el proceso se interrumpe.
func saveTasks(path string, tasks []Task) (err error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(tasks); err != nil {
		return fmt.Errorf("cannot encode tasks: %w", err)
	}

	temp, err := os.CreateTemp(".", path+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot create temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			temp.Close()
			os.Remove(temp.Name())
		}
	}()

	if _, err = temp.Write(buffer.Bytes()); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	// CreateTemp usa 0600; se restauran los permisos habituales.
	if err = os.Chmod(temp.Name(), 0o644); err != nil {
		return fmt.Errorf("cannot set permissions on %s: %w", path, err)
	}
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("cannot sync %s: %w", path, err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("cannot close %s: %w", path, err)
	}
	if err = os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("cannot save %s: %w", path, err)
	}
	return nil
}

// findTask convierte el argumento en ID y devuelve la posición de la tarea.
func findTask(tasks []Task, rawID string) (int, error) {
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid ID %q: it must be a positive integer", rawID)
	}
	for i, task := range tasks {
		if task.ID == id {
			return i, nil
		}
	}
	return 0, fmt.Errorf("task with ID %d not found", id)
}

func parseDescription(raw string) (string, error) {
	description := strings.TrimSpace(raw)
	if description == "" {
		return "", errors.New("description cannot be empty")
	}
	return description, nil
}

// nextID devuelve el mayor ID existente más uno.
func nextID(tasks []Task) int {
	highest := 0
	for _, task := range tasks {
		highest = max(highest, task.ID)
	}
	return highest + 1
}

func isValidStatus(status string) bool {
	switch status {
	case statusTodo, statusInProgress, statusDone:
		return true
	}
	return false
}

// now devuelve la hora UTC sin fracciones de segundo (RFC 3339).
func now() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}