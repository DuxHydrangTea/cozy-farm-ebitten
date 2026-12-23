package river

import rivercontent "cozyfarm.local/golang/content/river"

// UseContent installs one validated content snapshot BEFORE constructing a
// session. All registrants in this process must use the same version; do not
// hot-swap content while a State is running. An authoritative future server
// can load/digest the same package without graphics, installed art, or saves.
func UseContent(c *rivercontent.Registry) error {
	if err := rivercontent.Activate(c); err != nil {
		return err
	}
	RefreshObjectCatalog()
	return nil
}
