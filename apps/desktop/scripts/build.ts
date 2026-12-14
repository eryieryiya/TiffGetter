import { copyFileSync, cpSync, lstatSync, mkdirSync, mkdtempSync, realpathSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join, resolve } from "node:path";

const app = resolve(import.meta.dir, "..");
const source = resolve(app, "../../python");
const staging = mkdtempSync(join(realpathSync(tmpdir()), "tiffgetter-desktop-"));
const python = join(staging, "python");

try {
  mkdirSync(python);
  for (const file of ["LICENSE", "README.md", "pyproject.toml", "config.py", "coordinate_loader.py"]) {
    copyFileSync(join(source, file), join(python, file));
  }
  for (const pkg of ["tiffgetter", "core", "providers", "utils"]) {
    cpSync(join(source, pkg), join(python, pkg), {
      recursive: true,
      filter(path) {
        const entry = lstatSync(path);
        if (entry.isDirectory()) {
          const name = basename(path);
          return name !== "__pycache__" && !name.startsWith(".");
        }
        return entry.isFile() && path.endsWith(".py");
      },
    });
  }

  const result = Bun.spawnSync(["mygo", "build", ...process.argv.slice(2)], {
    cwd: app,
    env: { ...process.env, TIFFGETTER_BUILD_PYTHON: python },
    stdio: ["inherit", "inherit", "inherit"],
  });
  process.exitCode = result.exitCode;
} finally {
  rmSync(staging, { recursive: true, force: true });
}
