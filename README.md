# Task Tracker CLI

Aplicación de línea de comandos (CLI) desarrollada en Go usando únicamente su biblioteca estándar para gestionar tareas en JSON.

## Compilación y uso

    go build -o task-cli
    ./task-cli add "Mi primera tarea"
    ./task-cli list
    ./task-cli mark-in-progress 1
    ./task-cli mark-done 1
    ./task-cli update 1 "Tarea actualizada"
    ./task-cli delete 1
