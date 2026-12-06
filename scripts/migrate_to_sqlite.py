#!/usr/bin/env python3
"""
Migration Utility: Import existing Nextcloud Cookbook recipe directories into SQLite database.

Usage:
    python3 scripts/migrate_to_sqlite.py
"""

import sys
import json
import logging
from pathlib import Path

# Add project root to path
PROJECT_ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(PROJECT_ROOT))

from app.config import IMAGES_DIR, DB_PATH
from app.db import init_db
from app.services.recipe_service import save_recipe, slugify

logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(message)s")
logger = logging.getLogger("migration")


def migrate_legacy_recipes(recipes_dir: Path = None) -> int:
    """Scan recipe directories and import into SQLite."""
    if recipes_dir is None:
        recipes_dir = PROJECT_ROOT / "recipes"

    if not recipes_dir.exists():
        logger.warning(f"Recipes directory {recipes_dir} does not exist. Nothing to migrate.")
        return 0

    init_db()
    count = 0
    errors = 0

    logger.info(f"Scanning for recipes in {recipes_dir}...")

    # Iterate through all subdirectories in recipes/
    for folder in sorted(recipes_dir.iterdir()):
        if not folder.is_dir() or folder.name.startswith("."):
            continue

        recipe_json_path = folder / "recipe.json"
        if not recipe_json_path.exists():
            continue

        try:
            with open(recipe_json_path, "r", encoding="utf-8") as f:
                data = json.load(f)

            # Check for image files
            img_bytes = None
            for img_name in ("full.jpg", "thumb.jpg", "photo.jpg"):
                img_path = folder / img_name
                if img_path.exists():
                    try:
                        with open(img_path, "rb") as img_file:
                            img_bytes = img_file.read()
                        break
                    except Exception:
                        pass

            recipe_id = slugify(data.get("name", folder.name))
            save_recipe(data, recipe_id=recipe_id, image_bytes=img_bytes)
            count += 1
            logger.info(f"  [{count}] Migrated: {data.get('name', folder.name)} -> {recipe_id}")

        except Exception as e:
            errors += 1
            logger.error(f"  Failed to migrate {folder.name}: {e}")

    logger.info(f"Migration complete: {count} recipes imported, {errors} errors.")
    return count


if __name__ == "__main__":
    count = migrate_legacy_recipes()
    print(f"\nSuccessfully migrated {count} recipes to SQLite at: {DB_PATH}")
