resource "fianu_index" "prod_repos" {
  path = "f.indexes.repos.prod"
  name = "Production Repositories"

  detail = {
    description = "All repositories tagged tier=prod, owned by an engineering team."
    asset_type  = "repository"
    expressions = [
      { source = "$asset.labels.tier.(string) == 'prod'" },
      { source = "$asset.properties.owner.(string).startsWith('team-')" },
    ]
  }
}
