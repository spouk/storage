package storage

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v4/pgxpool"
)

// Хранилище данных.
type Storage struct {
	db *pgxpool.Pool
}

// Конструктор, принимает строку подключения к БД.
func New(constr string) (*Storage, error) {
	db, err := pgxpool.Connect(context.Background(), constr)
	if err != nil {
		return nil, err
	}
	s := Storage{
		db: db,
	}
	return &s, nil
}

// Задача.
type Task struct {
	ID         int
	Opened     int64
	Closed     int64
	AuthorID   int
	AssignedID int
	Title      string
	Content    string
}

// NewTask создаёт новую задачу и возвращает её id.
func (s *Storage) NewTask(t Task) (int, error) {
	var id int
	err := s.db.QueryRow(context.Background(), `
		INSERT INTO tasks (opened, closed, author_id, assigned_id, title, content)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;
		`,
		t.Opened,
		t.Closed,
		t.AuthorID,
		t.AssignedID,
		t.Title,
		t.Content,
	).Scan(&id)
	return id, err
}

// Tasks возвращает список всех задач из БД.
func (s *Storage) Tasks() ([]Task, error) {
	return s.getTasks(0, 0, 0)
}

// TasksByAuthor возвращает список задач по автору.
func (s *Storage) TasksByAuthor(authorID int) ([]Task, error) {
	return s.getTasks(0, authorID, 0)
}

// TasksByLabel возвращает список задач по метке.
func (s *Storage) TasksByLabel(labelID int) ([]Task, error) {
	return s.getTasks(0, 0, labelID)
}

// getTasks - внутренний метод для получения задач с фильтрацией
func (s *Storage) getTasks(taskID, authorID, labelID int) ([]Task, error) {
	// Базовый запрос
	query := `
		SELECT DISTINCT
			t.id,
			t.opened,
			t.closed,
			t.author_id,
			t.assigned_id,
			t.title,
			t.content
		FROM tasks t
		LEFT JOIN tasks_labels tl ON t.id = tl.task_id
		WHERE
			($1 = 0 OR t.id = $1) AND
			($2 = 0 OR t.author_id = $2) AND
			($3 = 0 OR tl.label_id = $3)
		ORDER BY t.id;
	`

	rows, err := s.db.Query(context.Background(), query, taskID, authorID, labelID)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var tasks []Task
	for rows.Next() {
		var t Task
		err = rows.Scan(
			&t.ID,
			&t.Opened,
			&t.Closed,
			&t.AuthorID,
			&t.AssignedID,
			&t.Title,
			&t.Content,
		)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}

	return tasks, rows.Err()
}

// UpdateTask обновляет задачу по id.
func (s *Storage) UpdateTask(id int, t Task) error {
	// Проверяем существование задачи
	var exists bool
	err := s.db.QueryRow(context.Background(),
		"SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1)", id).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("task with id %d not found", id)
	}

	_, err = s.db.Exec(context.Background(), `
		UPDATE tasks 
		SET opened = $1, 
		    closed = $2, 
		    author_id = $3, 
		    assigned_id = $4, 
		    title = $5, 
		    content = $6
		WHERE id = $7;
		`,
		t.Opened,
		t.Closed,
		t.AuthorID,
		t.AssignedID,
		t.Title,
		t.Content,
		id,
	)
	return err
}

// DeleteTask удаляет задачу по id.
func (s *Storage) DeleteTask(id int) error {
	// Удаляем связи с метками сначала
	_, err := s.db.Exec(context.Background(),
		"DELETE FROM tasks_labels WHERE task_id = $1", id)
	if err != nil {
		return err
	}

	// Удаляем саму задачу
	result, err := s.db.Exec(context.Background(),
		"DELETE FROM tasks WHERE id = $1", id)
	if err != nil {
		return err
	}

	// Проверяем, была ли удалена хотя бы одна строка
	if result.RowsAffected() == 0 {
		return fmt.Errorf("task with id %d not found", id)
	}

	return nil
}

// GetTaskByID возвращает задачу по её ID
func (s *Storage) GetTaskByID(id int) (*Task, error) {
	tasks, err := s.getTasks(id, 0, 0)
	if err != nil {
		return nil, err
	}

	if len(tasks) == 0 {
		return nil, fmt.Errorf("task with id %d not found", id)
	}

	return &tasks[0], nil
}

// AddLabelToTask добавляет метку к задаче
func (s *Storage) AddLabelToTask(taskID, labelID int) error {
	// Проверяем существование задачи
	var taskExists bool
	err := s.db.QueryRow(context.Background(),
		"SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1)", taskID).Scan(&taskExists)
	if err != nil {
		return err
	}
	if !taskExists {
		return fmt.Errorf("task with id %d not found", taskID)
	}

	// Проверяем существование метки
	var labelExists bool
	err = s.db.QueryRow(context.Background(),
		"SELECT EXISTS(SELECT 1 FROM labels WHERE id = $1)", labelID).Scan(&labelExists)
	if err != nil {
		return err
	}
	if !labelExists {
		return fmt.Errorf("label with id %d not found", labelID)
	}

	// Проверяем, не существует ли уже такая связь
	var relationExists bool
	err = s.db.QueryRow(context.Background(),
		"SELECT EXISTS(SELECT 1 FROM tasks_labels WHERE task_id = $1 AND label_id = $2)",
		taskID, labelID).Scan(&relationExists)
	if err != nil {
		return err
	}
	if relationExists {
		return fmt.Errorf("label %d already assigned to task %d", labelID, taskID)
	}

	// Добавляем связь
	_, err = s.db.Exec(context.Background(),
		"INSERT INTO tasks_labels (task_id, label_id) VALUES ($1, $2)",
		taskID, labelID)
	return err
}

// RemoveLabelFromTask удаляет метку из задачи
func (s *Storage) RemoveLabelFromTask(taskID, labelID int) error {
	result, err := s.db.Exec(context.Background(),
		"DELETE FROM tasks_labels WHERE task_id = $1 AND label_id = $2",
		taskID, labelID)
	if err != nil {
		return err
	}

	if result.RowsAffected() == 0 {
		return fmt.Errorf("label %d not found for task %d", labelID, taskID)
	}

	return nil
}

// GetTaskLabels возвращает метки задачи
func (s *Storage) GetTaskLabels(taskID int) ([]int, error) {
	rows, err := s.db.Query(context.Background(),
		"SELECT label_id FROM tasks_labels WHERE task_id = $1", taskID)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var labels []int
	for rows.Next() {
		var labelID int
		err = rows.Scan(&labelID)
		if err != nil {
			return nil, err
		}
		labels = append(labels, labelID)
	}

	return labels, rows.Err()
}
