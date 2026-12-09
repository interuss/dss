# Dockerfile for ensuring repo hygiene
#
# `docker build` should be run from this folder

FROM python:3.16.0a1@sha256:b977a241709204181414e9f3adb87141df52319e0aee6427077e18fa34f29a67
ADD ./requirements.txt /app/requirements.txt
RUN pip install -r /app/requirements.txt
RUN rm -rf __pycache__
ADD . /app
WORKDIR /app

ENTRYPOINT ["python", "repo_hygiene.py"]
