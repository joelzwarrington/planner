package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

// taskForm has the fields of a task, as written by the user.
type taskForm struct {
	Text     string // see planner.TaskWords
	Priority string
	Due      string

	// These are for editing a task.
	ID       string
	Revision string // that the user saw
	Current  string // the task, if someone else changed it
}

func readTaskForm(r *http.Request) taskForm {
	return taskForm{
		Text:     strings.Join(strings.Fields(r.PostFormValue("text")), " "),
		Priority: strings.TrimSpace(r.PostFormValue("priority")),
		Due:      strings.TrimSpace(r.PostFormValue("due")),
		ID:       r.PostFormValue("id"),
		Revision: r.PostFormValue("revision"),
	}
}

func newTaskForm(item syncer.Item) taskForm {
	t := todotxt.ParseTask(item.Text)
	f := taskForm{Text: planner.TaskWords(t), ID: item.ID, Revision: item.Revision}
	if t.Priority != todotxt.NoPriority {
		f.Priority = string(rune(t.Priority))
	}
	if due, ok := planner.Due(t); ok {
		f.Due = planner.FormatDate(due)
	}
	return f
}

// formError returns what to tell the user about an error with the form's values.
// It reports false for other errors.
func formError(err error) (string, bool) {
	if e, ok := errors.AsType[*planner.FieldError](err); ok {
		return fmt.Sprintf("Check the %s: %v.", e.Field, e.Err), true
	}
	if e, ok := errors.AsType[*statusError](err); ok {
		return "That can't be saved: " + e.message + ".", true
	}
	return "", false
}

func (s *Server) addTask(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	form := readTaskForm(r)
	err := s.createTask(r, userID, spaceID, form)
	if message, ok := formError(err); ok {
		return s.renderItems(w, r, userID, spaceID, planner.KindTasks, http.StatusBadRequest, form, message)
	}
	if err != nil {
		return err
	}
	redirectToTasks(w, r, spaceID)
	return nil
}

func (s *Server) createTask(r *http.Request, userID, spaceID string, form taskForm) error {
	if form.Text == "" {
		return &planner.FieldError{Field: "text", Err: errors.New("can't be empty")}
	}
	var fields planner.TaskFields
	if form.Priority != "" {
		fields.Priority = &form.Priority
	}
	if form.Due != "" {
		fields.Due = &form.Due
	}
	t, err := planner.NewTask(form.Text, fields, planner.DateOf(s.now(r)))
	if err != nil {
		return err
	}
	return createItem(func(id string) error {
		t.Tags["id"] = id
		return s.writeTask(r, userID, spaceID, "", t)
	})
}

// createItem calls write with a new ID, and again with another if it's taken.
func createItem(write func(id string) error) error {
	var err error
	for range 3 {
		if err = write(planner.NewID()); !errors.Is(err, syncer.ErrConflict) {
			return err
		}
	}
	return err
}

func (s *Server) writeTask(r *http.Request, userID, spaceID, revision string, t todotxt.Task) error {
	return s.writeItem(r, userID, spaceID, planner.KindTasks, t.Tags["id"], revision, t.Raw())
}

// writeItem replaces the revision of an item, which is empty for a new one.
func (s *Server) writeItem(r *http.Request, userID, spaceID, kind, id, revision, text string) error {
	if err := checkItem(kind, id, text); err != nil {
		return err
	}
	op := syncer.Update
	if revision == "" {
		op = syncer.Create
	}
	_, err := s.write(r.Context(), userID, spaceID, kind, id, revision, &text, op)
	return err
}

func (s *Server) editTaskPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	id := r.URL.Query().Get("id")
	if id == "" { // it's lost when signing in
		redirectToTasks(w, r, spaceID)
		return nil
	}
	item, err := s.store.item(r.Context(), spaceID, planner.KindTasks, id)
	if err != nil {
		return err
	}
	return s.renderTask(w, r, userID, spaceID, http.StatusOK, newTaskForm(item), "")
}

func (s *Server) renderTask(w http.ResponseWriter, r *http.Request, userID, spaceID string, status int, form taskForm, message string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	return render(w, status, "task", page{
		Title:    "Edit task",
		SignedIn: true,
		Error:    message,
		Menu:     &spaceMenu{Current: space, Spaces: spaces, Kind: planner.KindTasks},
		Data:     form,
	})
}

func (s *Server) editTask(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	form := readTaskForm(r)
	item, err := s.store.item(r.Context(), spaceID, planner.KindTasks, form.ID)
	if err != nil {
		return err
	}
	if item.Revision == form.Revision {
		t := todotxt.ParseTask(item.Text)
		if err = planner.RewriteTask(&t, form.Text, form.Priority, form.Due); err == nil {
			err = s.writeTask(r, userID, spaceID, form.Revision, t)
		}
	} else {
		err = syncer.ErrConflict
	}
	if errors.Is(err, syncer.ErrConflict) {
		// Keep what the user wrote, and let them decide.
		if item, err = s.store.item(r.Context(), spaceID, planner.KindTasks, form.ID); err != nil {
			return err
		}
		form.Revision, form.Current = item.Revision, planner.ItemText(planner.KindTasks, item.Text)
		return s.renderTask(w, r, userID, spaceID, http.StatusConflict, form, "This task was changed while you were editing it. Save again to replace it with your version.")
	}
	if message, ok := formError(err); ok {
		return s.renderTask(w, r, userID, spaceID, http.StatusBadRequest, form, message)
	}
	if err != nil {
		return err
	}
	redirectToTasks(w, r, spaceID)
	return nil
}

// setTaskDone changes the current revision of a task, as it doesn't matter if the
// user saw an older one.
func (s *Server) setTaskDone(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	item, err := s.store.item(r.Context(), spaceID, planner.KindTasks, r.PostFormValue("id"))
	if err != nil {
		return err
	}
	t := todotxt.ParseTask(item.Text)
	if planner.SetDone(&t, r.PostFormValue("done") == "true", planner.DateOf(s.now(r))) {
		if err := s.writeTask(r, userID, spaceID, item.Revision, t); err != nil {
			return err
		}
	}
	redirectToTasks(w, r, spaceID)
	return nil
}

func redirectToTasks(w http.ResponseWriter, r *http.Request, spaceID string) {
	http.Redirect(w, r, "/spaces/"+url.PathEscape(spaceID)+"/tasks", http.StatusSeeOther)
}
