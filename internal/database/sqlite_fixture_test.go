package database

import (
	"context"

	appconfig "datavim/internal/config"
	"datavim/internal/testutil"
)

func testConnectDatabase(ctx context.Context, profile appconfig.Profile, limit int) (*Database, error) {
	if profile.Str("driver") != "demo" {
		return Connect(ctx, profile, limit)
	}
	session, err := testutil.OpenSQL(ctx)
	if err != nil {
		return nil, err
	}
	return NewSQL("demo", profile, session, limit), nil
}
func testIntrospectCatalog(ctx context.Context, p appconfig.Profile) (CatalogData, error) {
	d, err := testConnectDatabase(ctx, p, 200)
	if err != nil {
		return CatalogData{}, err
	}
	defer d.Close()
	return ReadCatalog(ctx, p, d)
}
func testIntrospectTables(ctx context.Context, p appconfig.Profile) ([]TableName, error) {
	d, err := testConnectDatabase(ctx, p, 200)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return TableNames(ctx, p, d)
}
