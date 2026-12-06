# Recipe Library & Meal Planner Workspace

This workspace contains a collection of recipes organized in the **Nextcloud Cookbook** structure.

## Workspace Layout
- `recipes/`: Contains individual recipe directories named after each recipe. Each folder holds:
  - `recipe.json`: Schema.org standard Recipe JSON object
  - `full.jpg`: Full recipe hero photo
  - `thumb.jpg` / `thumb16.jpg`: Resized thumbnails
  - `import.html`: Original web page source
- `scripts/`: Contains python utilities:
  - `scripts/import_recipe.py`: Tool to import recipes from URLs and maintain the catalog.
- `catalog.json` & [RECIPES_INDEX.md](file://./RECIPES_INDEX.md): Master indexes of all recipes.

## Available Commands
- To add a new recipe from any web URL:
  ```bash
  python3 scripts/import_recipe.py --url "<URL>"
  ```
- To add a new recipe from an image or packaging photo:
  ```bash
  python3 scripts/import_recipe.py --photo "<IMAGE_PATH>"
  ```
- To update the catalog index after adding or editing recipes:
  ```bash
  python3 scripts/import_recipe.py --reindex
  ```

## Agent Guidelines
- When the user asks for meal plans, dinner ideas, or recipe recommendations:
  1. Inspect `catalog.json` or search the `recipes/` folders.
  2. Respect cooking time constraints, dietary needs, or ingredients on hand.
  3. Offer structured meal plans and consolidated grocery lists organized by grocery aisle.
- When the user asks to add or import a recipe:
  - If a URL is provided, run `python3 scripts/import_recipe.py --url "<URL>"`.
  - If raw recipe text is provided, format it into schema.org `recipe.json`, create a folder in `recipes/`, and re-index.
