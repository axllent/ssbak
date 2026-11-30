package sspak

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

const objectCountsQuery = "^SELECT .*information_schema.triggers.*information_schema.routines.*information_schema.events"

func TestUnsavedObjectsWarning(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                       string
		triggers, routines, events int
		want                       string
	}{
		{name: "none", want: ""},
		{
			name: "one of each", triggers: 1, routines: 1, events: 1,
			want: "Warning: the database contains 1 trigger, 1 stored routine, 1 event. ssbak does not include " +
				"triggers, stored routines or events in a snapshot, so they will not be restored.",
		},
		{
			name: "several", triggers: 3, routines: 2,
			want: "Warning: the database contains 3 triggers, 2 stored routines. ssbak does not include " +
				"triggers, stored routines or events in a snapshot, so they will not be restored.",
		},
		{
			name: "events only", events: 2,
			want: "Warning: the database contains 2 events. ssbak does not include " +
				"triggers, stored routines or events in a snapshot, so they will not be restored.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db, mock, err := sqlmock.New()
			require.NoError(t, err)

			t.Cleanup(func() { _ = db.Close() })

			mock.ExpectQuery(objectCountsQuery).WillReturnRows(
				sqlmock.NewRows([]string{"t", "r", "e"}).AddRow(tt.triggers, tt.routines, tt.events))

			require.Equal(t, tt.want, unsavedObjectsWarning(t.Context(), db))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// A failure to read the counts must never stop a save.
func TestUnsavedObjectsWarning_QueryError(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	require.NoError(t, err)

	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectQuery(objectCountsQuery).WillReturnError(errors.New("boom"))

	require.Empty(t, unsavedObjectsWarning(t.Context(), db))
}
