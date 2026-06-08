#!/bin/bash

IMAGES=(
    "roldyoran/go-client"
    "alpine"
)

COMANDOS=(
    "docker run -d --cgroup-parent=P1Containers.slice roldyoran/go-client"
    "docker run -d --cgroup-parent=P1Containers.slice alpine sh -c \"while true; do echo '2^20' | bc > /dev/null; sleep 2; done\""
    "docker run -d --cgroup-parent=P1Containers.slice alpine sleep 240"
)

DESCRIPCIONES=(
    "go-client"
    "alpine con cálculo de 2^20 cada 2 segundos"
    "alpine con sleep de 240 segundos"
)

# pull de las imágenes necesarias
for img in "${IMAGES[@]}"; do
    docker pull "$img"
done

echo "Iniciando la creación de 5 contenedores aleatorios..."
echo "--------------------------------------------------"

for i in {1..5}; do
    RANDOM_INDEX=$(( RANDOM % ${#COMANDOS[@]} ))
    
    DOCKER_CMD=${COMANDOS[$RANDOM_INDEX]}
    
    echo "Contenedor $i/5: Ejecutando selección aleatoria..."
    echo "Selección: ${DESCRIPCIONES[$RANDOM_INDEX]}"
    
    eval "$DOCKER_CMD"
    
    echo "--------------------------------------------------"
done

echo "¡Proceso terminado! Los 5 contenedores han sido lanzados."