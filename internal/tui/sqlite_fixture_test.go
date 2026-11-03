package tui

import (
	"context"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
	"datavim/internal/testutil"
)

func testConnectDatabase(ctx context.Context, profile appconfig.Profile, limit int) (*database.Database, error) {
	if profile.Str("driver") != "demo" {
		return database.Connect(ctx, profile, limit)
	}
	session, err := testutil.OpenSQL(ctx)
	if err != nil {
		return nil, err
	}
	return database.NewSQL("demo", profile, session, limit), nil
}
func testIntrospectCatalog(ctx context.Context, p appconfig.Profile) (database.CatalogData, error) {
	d, err := testConnectDatabase(ctx, p, 200)
	if err != nil {
		return database.CatalogData{}, err
	}
	defer d.Close()
	return database.ReadCatalog(ctx, p, d)
}
func testIntrospectTables(ctx context.Context, p appconfig.Profile) ([]database.TableName, error) {
	d, err := testConnectDatabase(ctx, p, 200)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return database.TableNames(ctx, p, d)
}
