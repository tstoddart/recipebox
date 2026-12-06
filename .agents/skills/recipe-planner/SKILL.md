---
name: recipe-planner
description: >-
  Search, meal plan, scale ingredients, generate shopping lists, and import new
  recipes for this Nextcloud Cookbook recipe collection.
---

# Recipe Manager & Meal Planner Skill

This skill allows Gemini to interact with your local Nextcloud Cookbook recipe library, generate meal plans, calculate ingredients, create consolidated shopping lists, and import new recipes.

## Recipe Library Layout

- `recipes/`: All recipes stored as subfolders in Nextcloud Cookbook format.
  - `recipe.json`: Schema.org standard Recipe JSON object
  - `full.jpg`: Full recipe hero image
  - `thumb.jpg` / `thumb16.jpg`: Scaled thumbnails
  - `import.html`: Saved raw HTML source
- `scripts/`: Contains `import_recipe.py` for importing and cataloging.
- `catalog.json` & `RECIPES_INDEX.md`: Consolidated master catalogs at root.

## Key Capabilities

### 1. Recipe Search & Filtering
- Search `catalog.json` or `RECIPES_INDEX.md` by cuisine, protein, cooking method (e.g. pressure cooker, skillet, grill), preparation time, or dietary restrictions.
- Read individual `recipes/<Recipe Name>/recipe.json` files for detailed step-by-step instructions or ingredient lists.

### 2. Meal Planning
- Propose balanced weekly or daily meal plans matching user preferences (e.g., fast weeknight meals < 30 mins, high-protein, vegetarian, batch cooking).
- Optimize for shared ingredients to minimize food waste across recipes.

### 3. Smart Shopping Lists
- Consolidate ingredients across chosen recipes for a meal plan.
- Categorize ingredients by supermarket aisle (Produce, Meat & Seafood, Dairy & Eggs, Pantry & Spices, Bakery).
- Scale ingredient quantities based on target servings.

### 4. Importing New Recipes
To import a new recipe into this library in standard Nextcloud Cookbook format:
```bash
python3 scripts/import_recipe.py --url "<RECIPE_URL>"
```
Or from an image / packaging photo:
```bash
python3 scripts/import_recipe.py --photo "<IMAGE_PATH>"
```
Or parse text/custom recipes into `recipe.json` inside a new subfolder in `recipes/` and re-index with:
```bash
python3 scripts/import_recipe.py --reindex
```
